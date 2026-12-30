/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package performance

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/moderneinc/recipes-go/diagnostic"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	recipegolang "github.com/openrewrite/rewrite/rewrite-go/pkg/recipe/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/template"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

var (
	siN          = template.Expr("siN")
	itoaSprintf  = matcher.NewMethodMatcher("fmt Sprintf(..)")
	itoaTemplate = template.ExpressionTemplate(fmt.Sprintf(`strconv.Itoa(%s)`, siN)).
			Captures(siN).Imports("strconv").Build()
)

// PreferStrconvItoa requires evidence of an actual int value, not just the
// SDK's scalar type: its attribution still erases pointer layers.
type PreferStrconvItoa struct{ recipe.ScanningBase }

func (r *PreferStrconvItoa) Name() string {
	return "org.openrewrite.golang.codequality.PreferStrconvItoa"
}
func (r *PreferStrconvItoa) DisplayName() string {
	return "Prefer strconv.Itoa over fmt.Sprintf"
}
func (r *PreferStrconvItoa) Description() string {
	return "Replace `fmt.Sprintf(\"%d\", n)` with `strconv.Itoa(n)` when file-local, sibling-independent source evidence and original attribution prove an int value and a safe import binding."
}
func (r *PreferStrconvItoa) Tags() []string { return []string{"performance"} }

func (r *PreferStrconvItoa) DiagnosticMappings() []diagnostic.Mapping {
	return []diagnostic.Mapping{
		{DiagnosticID: "perfsprint", Tool: diagnostic.GolangciLint, HasFix: true},
	}
}

func (r *PreferStrconvItoa) InitialValue(*recipe.ExecutionContext) any {
	return &itoaEvidence{files: map[string]*itoaSource{}, plans: map[uuid.UUID]itoaPlan{}}
}
func (r *PreferStrconvItoa) Scanner(a any) recipe.TreeVisitor {
	return visitor.Init(&itoaScanner{evidence: a.(*itoaEvidence)})
}
func (r *PreferStrconvItoa) EditorWithData(a any) recipe.TreeVisitor {
	evidence := a.(*itoaEvidence)
	evidence.resolve()
	return visitor.Init(&itoaEditor{evidence: evidence})
}

type itoaScanner struct {
	visitor.GoVisitor
	evidence *itoaEvidence
	file     *itoaSource
}

func (v *itoaScanner) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	v.file = v.evidence.add(cu)
	return v.GoVisitor.VisitCompilationUnit(cu, p)
}
func (v *itoaScanner) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	mi = v.GoVisitor.VisitMethodInvocation(mi, p).(*java.MethodInvocation)
	if v.file != nil && itoaCandidate(mi) {
		typ := matcher.TypeOfExpression(mi.Arguments.Elements[1].Element)
		_, literalType := typ.(*java.JavaTypePrimitive)
		name := matcher.GetFullyQualifiedName(typ)
		v.file.calls = append(v.file.calls, itoaCall{
			id: mi.ID, text: printer.Print(mi.WithPrefix(java.EmptySpace)),
			intType:      matcher.IsSameGoType(typ, &java.JavaTypeClass{FullyQualifiedName: "int", Kind: "Class"}),
			constantType: literalType || name == "untyped int" || name == "untyped rune",
		})
	}
	return mi
}

// The matcher checks the attributed source binding, including aliased imports.
// An ellipsis is a distinct tree and cannot pass the value proof.
func itoaCandidate(mi *java.MethodInvocation) bool {
	if !itoaSprintf.Matches(mi) || len(mi.Arguments.Elements) != 2 {
		return false
	}
	literal, ok := mi.Arguments.Elements[0].Element.(*java.Literal)
	return ok && literal.Value == "%d"
}

type itoaEditor struct {
	visitor.GoVisitor
	evidence        *itoaEvidence
	sourcePath      string
	sourceUnchanged bool
}

func (v *itoaEditor) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	v.sourcePath = cu.SourcePath
	scanned := v.evidence.files[cu.SourcePath]
	v.sourceUnchanged = scanned != nil && scanned.text == printer.Print(cu)
	return v.GoVisitor.VisitCompilationUnit(cu, p)
}
func (v *itoaEditor) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	mi = v.GoVisitor.VisitMethodInvocation(mi, p).(*java.MethodInvocation)
	if !itoaCandidate(mi) {
		return mi
	}
	plan, ok := v.evidence.plans[mi.ID]
	if !ok || !v.sourceUnchanged {
		plan.reason = "No complete source binding and value-shape proof"
	}
	if plan.reason != "" {
		itoaRecordHeld(p, mi.ID, v.sourcePath, strings.TrimSpace(printer.Print(mi)), plan.reason)
		return mi
	}
	replacement, ok := itoaTemplate.Apply(v.Cursor(), template.NewMatchResult().Bind(siN, mi.Arguments.Elements[1].Element)).(*java.MethodInvocation)
	if !ok {
		return mi
	}
	if plan.qualifier != "strconv" {
		selectCopy := *replacement.Select
		selectCopy.Element = selectCopy.Element.(*java.Identifier).WithName(plan.qualifier)
		copy := *replacement
		copy.Select = &selectCopy
		replacement = &copy
	}
	var alias *string
	if plan.qualifier != "strconv" {
		alias = &plan.qualifier
	}
	recipegolang.MaybeAddImport(v, "strconv", alias, false)
	v.DoAfterVisit(recipe.Service[*recipegolang.ImportService](nil).RemoveUnusedImportsVisitor())
	return replacement
}

func (r *PreferStrconvItoa) DataTables() []recipe.DataTableDescriptor {
	return []recipe.DataTableDescriptor{itoaHeldTable.Descriptor()}
}
