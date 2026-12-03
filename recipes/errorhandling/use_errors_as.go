/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package errorhandling

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/moderneinc/recipes-go/diagnostic"
	"github.com/moderneinc/recipes-go/recipes/internal/lstutil"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/format"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	recipegolang "github.com/openrewrite/rewrite/rewrite-go/pkg/recipe/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/template"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// UseErrorsAs deliberately extends matching to wrapped errors and custom As
// methods. A new block confines the target; the original if retains its ok
// declaration, condition and branches. Evidence that cannot prove a safe edit
// produces a held row, without modifying the candidate.
type UseErrorsAs struct{ recipe.ScanningBase }

func (r *UseErrorsAs) Name() string        { return "org.openrewrite.golang.codequality.UseErrorsAs" }
func (r *UseErrorsAs) DisplayName() string { return "Use errors.As" }
func (r *UseErrorsAs) Description() string {
	return "Use `errors.As` for wrapper-aware error assertions, preserving the target and ok bindings inside a fresh block. Requires an owning module supporting Go 1.13 and proven types and import bindings. Unsupported assertions are recorded in `ErrorsAsHeldAssertions`."
}
func (r *UseErrorsAs) Tags() []string { return []string{"errorhandling", "lint"} }
func (r *UseErrorsAs) DiagnosticMappings() []diagnostic.Mapping {
	return []diagnostic.Mapping{{DiagnosticID: "errorlint", Tool: diagnostic.GolangciLint, HasFix: true}}
}
func (r *UseErrorsAs) DataTables() []recipe.DataTableDescriptor {
	return []recipe.DataTableDescriptor{ErrorsAsHeldAssertions.Descriptor()}
}
func (r *UseErrorsAs) InitialValue(*recipe.ExecutionContext) any { return newErrorsAsEvidence() }
func (r *UseErrorsAs) Scanner(acc any) recipe.TreeVisitor {
	return visitor.Init(&errorsAsScanner{acc: acc.(*errorsAsEvidence)})
}
func (r *UseErrorsAs) EditorWithData(acc any) recipe.TreeVisitor {
	return visitor.Init(&useErrorsAsVisitor{acc: acc.(*errorsAsEvidence)})
}

type ErrorsAsHeldAssertion struct{ SourcePath, Assertion, Reason string }

var ErrorsAsHeldAssertions = recipe.NewDataTable[ErrorsAsHeldAssertion](
	"org.openrewrite.golang.table.ErrorsAsHeldAssertions", "Held errors.As assertions",
	"Error assertion candidates left unchanged because a safe wrapper-aware conversion was not proven.",
	[]recipe.ColumnDescriptor{
		{Name: "sourcePath", DisplayName: "Source path", Description: "Source file containing the assertion.", Type: "String"},
		{Name: "assertion", DisplayName: "Assertion", Description: "Original comma-ok assertion initializer.", Type: "String"},
		{Name: "reason", DisplayName: "Reason", Description: "First unmet proof or unsupported shape; one row per held candidate.", Type: "String"},
	})

type useErrorsAsVisitor struct {
	visitor.GoVisitor
	acc        *errorsAsEvidence
	sourcePath string
	fileReason string
}

func (v *useErrorsAsVisitor) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	v.sourcePath = cu.SourcePath
	v.fileReason = v.acc.reason(cu.SourcePath)
	return v.GoVisitor.VisitCompilationUnit(cu, p)
}

type errorsAsCandidate struct {
	target, ok *java.Identifier
	assertion  *golang.TypeAssertion
	init       *golang.MultiAssignment
	condition  *java.If
}

func errorsAsMatch(swi *golang.StatementWithInit) *errorsAsCandidate {
	cond, ok := swi.Statement.(*java.If)
	if !ok {
		return nil
	}
	ma, ok := swi.Init.Element.(*golang.MultiAssignment)
	if !ok || !java.HasMarker[golang.ShortVarDecl](ma.Markers) || len(ma.Variables) != 2 || len(ma.Values) != 1 {
		return nil
	}
	ta, ok := ma.Values[0].Element.(*golang.TypeAssertion)
	if !ok || ta.AssertedType == nil {
		return nil
	}
	target, ok := ma.Variables[0].Element.(*java.Identifier)
	if !ok {
		return nil
	}
	boolean, ok := ma.Variables[1].Element.(*java.Identifier)
	if !ok {
		return nil
	}
	// Known non-error operands are unrelated assertions, not failed migrations.
	typ := matcher.TypeOfExpression(ta.Left.Element)
	if cls, resolved := typ.(*java.JavaTypeClass); resolved && cls.Kind != "" && cls.FullyQualifiedName != "error" && !errorsAsHasErrorMethod(cls) {
		return nil
	}
	return &errorsAsCandidate{target, boolean, ta, ma, cond}
}

func (v *useErrorsAsVisitor) VisitStatementWithInit(swi *golang.StatementWithInit, p any) java.J {
	// Recurse once, retaining any independent conversions in branch bodies.
	swi = v.GoVisitor.VisitStatementWithInit(swi, p).(*golang.StatementWithInit)
	c := errorsAsMatch(swi)
	if c == nil {
		return swi
	}
	reason := v.fileReason
	if reason == "" {
		reason = v.candidateReason(swi, c)
	}
	if reason != "" {
		v.hold(swi, c, reason, p)
		return swi
	}

	// Reuse the original variable's type and FieldType, including the binding
	// owner used by references in both branches. Only tree IDs/prefixes are new.
	target := *c.target
	target.ID = uuid.New()
	target.Prefix = java.SingleSpace
	ref := target
	ref.ID = uuid.New()
	ref.Prefix = java.EmptySpace
	call, ok := errorsAsTmpl.Instantiate(template.NewMatchResult().
		Bind(errorsAsErr, c.assertion.Left.Element).Bind(errorsAsTarget, &ref)).(*java.MethodInvocation)
	if !ok || len(call.Arguments.Elements) != 2 {
		v.hold(swi, c, "could not instantiate attributed stdlib errors.As", p)
		return swi
	}
	address, ok := call.Arguments.Elements[1].Element.(*golang.Unary)
	if !ok {
		v.hold(swi, c, "could not instantiate attributed target address", p)
		return swi
	}
	// Go's LST type model erases pointer layers. Template identifier captures
	// preserve the binding, but cannot infer the surrounding & expression.
	typedAddress := *address
	typedAddress.Type = target.Type
	typedCall := *call
	typedCall.Arguments.Elements = append([]java.RightPadded[java.Expression](nil), call.Arguments.Elements...)
	typedCall.Arguments.Elements[1].Element = &typedAddress
	call = &typedCall
	decl := &java.VariableDeclarations{ID: uuid.New(), Prefix: java.MakeSpace(nil, "\n"),
		Markers:   java.MakeMarkers(uuid.New(), []java.Marker{golang.VarKeyword{Ident: uuid.New()}}),
		TypeExpr:  lstutil.SetExprPrefix(c.assertion.AssertedType.Tree.Element, java.SingleSpace),
		Variables: []java.RightPadded[*java.VariableDeclarator]{{Element: &java.VariableDeclarator{ID: uuid.New(), Name: &target}}},
	}
	okIdent := *c.ok
	okIdent.Prefix = java.SingleSpace
	init := &java.Assignment{ID: uuid.New(), Markers: c.init.Markers, Variable: &okIdent, Type: c.ok.Type,
		Value: java.LeftPadded[java.Expression]{Before: java.SingleSpace, Element: lstutil.SetExprPrefix(call, java.SingleSpace)}}
	inner := *swi
	inner.Prefix = java.MakeSpace(nil, "\n")
	inner.Init.Element = init
	block := &java.Block{ID: uuid.New(), Prefix: swi.Prefix, Statements: []java.RightPadded[java.Statement]{{Element: decl}, {Element: &inner}}, End: java.MakeSpace(nil, "\n")}
	result := format.AutoFormat(block, p, nil, v.Cursor().Parent()).(java.J)
	recipegolang.MaybeAddImport(v, "errors", nil, false)
	return result
}

func (v *useErrorsAsVisitor) candidateReason(swi *golang.StatementWithInit, c *errorsAsCandidate) string {
	if v.Cursor().Parent() == nil {
		return "assertion has no enclosing block"
	}
	if _, ok := v.Cursor().Parent().Value().(*java.Block); !ok {
		return "unsupported labeled or else-if assertion"
	}
	if c.target.Name == "_" {
		return "blank assertion target is not addressable"
	}
	operand, ok := c.assertion.Left.Element.(*java.Identifier)
	if !ok {
		return "unsupported non-identifier operand"
	}
	if !errorsAsErrorType(operand.Type) {
		return "operand error assignability is unresolved"
	}
	if c.target.Name == operand.Name {
		return "target declaration would shadow the original operand"
	}
	if c.condition.Condition == nil {
		return "unsupported assertion condition"
	}
	cond, ok := c.condition.Condition.Tree.Element.(*java.Identifier)
	if !ok || c.ok.Name != "ok" || cond.Name != c.ok.Name {
		return "unsupported assertion condition"
	}
	if c.target.Type == nil || c.target.FieldType == nil || c.ok.Type == nil || c.ok.FieldType == nil {
		return "assertion binding attribution is incomplete"
	}
	typ, ok := c.target.Type.(*java.JavaTypeClass)
	if !ok || len(typ.TypeParameters) != 0 {
		return "target type is unresolved or generic"
	}
	// Interfaces are valid As targets even without an Error method. Concrete
	// types must carry a resolved error method set; names alone are no proof.
	if typ.Kind != "Interface" && !errorsAsErrorType(typ) {
		return "concrete target does not provably implement error"
	}
	comments := visitor.Init(&errorsAsComments{})
	comments.Visit(c.init, nil)
	if comments.found || len(swi.Init.After.Comments()) != 0 {
		return "comments in assertion initializer cannot be safely relocated"
	}
	return ""
}
func (v *useErrorsAsVisitor) hold(swi *golang.StatementWithInit, c *errorsAsCandidate, reason string, p any) {
	if ctx, ok := p.(*recipe.ExecutionContext); ok {
		key := "org.openrewrite.golang.UseErrorsAs.held:" + v.sourcePath + ":" + swi.ID.String()
		if _, seen := ctx.GetMessage(key); seen {
			return
		}
		ctx.PutMessage(key, true)
		ErrorsAsHeldAssertions.InsertRow(ctx, ErrorsAsHeldAssertion{v.sourcePath, strings.TrimSpace(printer.Print(c.init)), reason})
	}
}

type errorsAsComments struct {
	visitor.GoVisitor
	found bool
}

func (v *errorsAsComments) VisitSpace(s java.Space, p any) java.Space {
	if len(s.Comments()) > 0 {
		v.found = true
	}
	return s
}

func errorsAsErrorType(t java.JavaType) bool {
	cls, ok := t.(*java.JavaTypeClass)
	if !ok || len(cls.TypeParameters) != 0 {
		return false
	}
	return errorsAsHasErrorMethod(cls)
}

func errorsAsHasErrorMethod(cls *java.JavaTypeClass) bool {
	for _, m := range cls.Methods {
		if m != nil && m.Name == "Error" && len(m.ParameterTypes) == 0 && matcher.IsString(m.ReturnType) {
			return true
		}
	}
	return false
}

var (
	errorsAsErr    = template.Expr("err").WithType("error")
	errorsAsTarget = template.Ident("target")
	errorsAsTmpl   = template.ExpressionTemplate(fmt.Sprintf("errors.As(%s, &%s)", errorsAsErr, errorsAsTarget)).Captures(errorsAsErr, errorsAsTarget).Imports("errors").Build()
)
