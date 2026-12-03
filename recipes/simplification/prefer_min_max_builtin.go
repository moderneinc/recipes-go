/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package simplification

import (
	"strings"

	"github.com/moderneinc/recipes-go/recipes/internal/lstutil"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	recipegolang "github.com/openrewrite/rewrite/rewrite-go/pkg/recipe/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/template"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// PreferMinMaxBuiltin preserves math's floating-point and nonconstant semantics.
type PreferMinMaxBuiltin struct{ recipe.ScanningBase }

func (r *PreferMinMaxBuiltin) Name() string {
	return "org.openrewrite.golang.codequality.PreferMinMaxBuiltin"
}
func (r *PreferMinMaxBuiltin) DisplayName() string { return "Prefer min/max builtins" }
func (r *PreferMinMaxBuiltin) Description() string {
	return "Replace math.Min and math.Max with unshadowed Go 1.21+ builtins when a finite argument excludes their NaN/infinity difference and a nonconstant float64 argument preserves the result type and constant-expression behavior. Report held calls and preserve unknown or older modules, generated files, vendor and testdata."
}
func (r *PreferMinMaxBuiltin) Tags() []string { return []string{"cleanup", "simplification"} }
func (r *PreferMinMaxBuiltin) DataTables() []recipe.DataTableDescriptor {
	return []recipe.DataTableDescriptor{MinMaxMigrationTable.Descriptor()}
}
func (r *PreferMinMaxBuiltin) InitialValue(*recipe.ExecutionContext) any {
	return &slicesSortState{versions: newGoModuleVersions(), packages: map[string]map[string]bool{}}
}
func (r *PreferMinMaxBuiltin) Scanner(acc any) recipe.TreeVisitor {
	return visitor.Init(&slicesSortScanner{state: acc.(*slicesSortState)})
}
func (r *PreferMinMaxBuiltin) Editor() recipe.TreeVisitor {
	return r.EditorWithData(r.InitialValue(nil))
}
func (r *PreferMinMaxBuiltin) EditorWithData(acc any) recipe.TreeVisitor {
	return visitor.Init(&minMaxVisitor{state: acc.(*slicesSortState)})
}

var minMaxMatchers = map[string]*matcher.MethodMatcher{
	"Min": matcher.NewMethodMatcher("math Min(..)"),
	"Max": matcher.NewMethodMatcher("math Max(..)"),
}

// Every eligible replacement has two float64 operands and a float64 result.
// Let the compiler supply builtin flags and parameter metadata as well as types.
var minMaxBuiltinTemplates = map[string]*template.GoTemplate{
	"Min": template.ExpressionTemplate("min(minMaxValue, float64(0))").Context("var minMaxValue float64").Build(),
	"Max": template.ExpressionTemplate("max(minMaxValue, float64(0))").Context("var minMaxValue float64").Build(),
}

type minMaxVisitor struct {
	visitor.GoVisitor
	state                           *slicesSortState
	audit                           bool
	sourcePath, version, fileReason string
	names                           map[string]bool
	changed                         bool
}

func (v *minMaxVisitor) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	v.sourcePath = cu.SourcePath
	v.version, v.fileReason = v.state.versions.atLeast(cu.SourcePath, 21)
	sourcePath := "/" + strings.ReplaceAll(cu.SourcePath, "\\", "/")
	if strings.Contains(sourcePath, "/vendor/") || strings.Contains(sourcePath, "/testdata/") || httpContextGenerated(cu) {
		v.fileReason = "generated, vendor or testdata source"
	}
	// Version build constraints can change the file's language version independently of go.mod.
	for _, comment := range cu.Prefix.Comments() {
		if (strings.Contains(comment.Text, "go:build") || strings.Contains(comment.Text, "+build")) && strings.Contains(comment.Text, "go1.") {
			v.fileReason = "file has a Go version build constraint"
		}
	}
	inv := &slicesSortNames{names: map[string]bool{}, bound: map[string]bool{}}
	visitor.Init(inv).Visit(cu, nil)
	v.names = inv.names
	for name := range v.state.packages[slicesSortPackage(cu)] {
		v.names[name] = true
	}
	if cu.Imports != nil {
		for _, imp := range cu.Imports.Elements {
			if imp.Element.Alias != nil && imp.Element.Alias.Element.Name == "." {
				v.fileReason = "dot import requires binding analysis"
			}
		}
	}
	v.changed = false
	result := v.GoVisitor.VisitCompilationUnit(cu, p)
	if v.changed {
		v.DoAfterVisit(recipe.Service[*recipegolang.ImportService](nil).RemoveUnusedImportsVisitor())
	}
	return result
}
func (v *minMaxVisitor) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	// Decide on the original tree so the audit and transformation report identical prerequisites.
	m := minMaxMatchers[mi.Name.Name]
	matched := m != nil && m.Matches(mi)
	reason := ""
	if matched {
		reason = v.reason(mi)
		if ctx, ok := p.(*recipe.ExecutionContext); ok {
			MinMaxMigrationTable.InsertRow(ctx, MinMaxMigrationRow{SourcePath: v.sourcePath, CallExpression: strings.TrimSpace(printer.Print(mi)), ModuleGoVersion: v.version, Eligible: reason == "", HoldReason: reason})
		}
	}
	mi = v.GoVisitor.VisitMethodInvocation(mi, p).(*java.MethodInvocation)
	if !matched || reason != "" || v.audit {
		return mi
	}
	builtin, ok := minMaxBuiltinTemplates[mi.Name.Name].Instantiate(template.NewMatchResult()).(*java.MethodInvocation)
	if !ok || builtin.MethodType == nil {
		return mi
	}
	cp := *mi
	cp.Select = nil
	name := *mi.Name
	name.Name = strings.ToLower(name.Name)
	cp.MethodType = builtin.MethodType
	name.Type = builtin.MethodType
	cp.Name = &name
	v.changed = true
	return &cp
}
func (v *minMaxVisitor) reason(mi *java.MethodInvocation) string {
	if v.fileReason != "" {
		return v.fileReason
	}
	if v.names[strings.ToLower(mi.Name.Name)] {
		return "builtin name occurs in the file or package"
	}
	if mi.Select == nil || len(mi.Arguments.Elements) != 2 {
		return "unsupported callee or argument shape"
	}
	if len(mi.Select.Element.GetPrefix().Comments()) > 0 || len(mi.Select.After.Comments()) > 0 || len(mi.Name.Prefix.Comments()) > 0 {
		return "callee comments require preservation"
	}
	// Parentheses do not turn a discarded call into a value-consuming expression.
	// Case labels do consume values, unlike statements in a case body.
	child := v.Cursor().Value()
	for parent := v.Cursor().Parent(); parent != nil; parent = parent.Parent() {
		switch n := parent.Value().(type) {
		case *java.Parentheses:
			child = n
			continue
		case *golang.GoStmt, *golang.Defer, *golang.ExpressionStatement, *golang.StatementWithInit, *java.ForControl, *java.Block, *java.Label, *golang.CommClause:
			return "builtin result cannot be discarded as a statement"
		case *java.Case:
			for _, statement := range n.Body.Elements {
				if statement.Element == child {
					return "builtin result cannot be discarded as a statement"
				}
			}
		}
		break
	}
	a, b := mi.Arguments.Elements[0].Element, mi.Arguments.Elements[1].Element
	if !minMaxFloat64(a) || !minMaxFloat64(b) {
		return "float64 argument attribution unavailable"
	}
	if !minMaxFinite(a) && !minMaxFinite(b) {
		return "NaN/infinity equivalence is not established"
	}
	if !minMaxNonconstant(a) && !minMaxNonconstant(b) {
		return "nonconstant result is not established"
	}
	return ""
}
func minMaxFloat64(e java.Expression) bool {
	typ := matcher.TypeOfExpression(e)
	if literal, ok := typ.(*java.JavaTypePrimitive); ok {
		return literal.Keyword == "double"
	}
	if minMaxConstant(e) && strings.HasPrefix(matcher.GetFullyQualifiedName(typ), "untyped ") {
		return matcher.IsNumeric(typ)
	}
	return matcher.IsSameGoType(typ, lstutil.NamedType("float64"))
}
func minMaxConstant(e java.Expression) bool {
	switch n := e.(type) {
	case *java.Literal:
		return true
	case *java.Identifier:
		return n.FieldType != nil && n.FieldType.FlagsBitMap&16 != 0
	case *java.FieldAccess:
		return n.Name.Element.FieldType != nil && n.Name.Element.FieldType.FlagsBitMap&16 != 0
	case *java.Parentheses:
		return minMaxConstant(n.Tree.Element)
	case *java.TypeCast:
		return minMaxConstant(n.Expr)
	case *java.Unary:
		return (n.Operator.Element == java.Positive || n.Operator.Element == java.Negate || n.Operator.Element == java.BitwiseNot) && minMaxConstant(n.Operand)
	case *java.Binary:
		return minMaxConstant(n.Left) && minMaxConstant(n.Right)
	}
	return false
}

// Go numeric constants and conversions of integers to float64 cannot be NaN or infinity.
func minMaxFinite(e java.Expression) bool {
	if minMaxConstant(e) {
		return true
	}
	switch n := e.(type) {
	case *java.Parentheses:
		return minMaxFinite(n.Tree.Element)
	case *java.TypeCast:
		if !minMaxFloat64(n) {
			return false
		}
		for _, typ := range []string{"int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64", "uintptr"} {
			if matcher.IsSameGoType(matcher.TypeOfExpression(n.Expr), lstutil.NamedType(typ)) {
				return true
			}
		}
	}
	return false
}
func minMaxNonconstant(e java.Expression) bool {
	switch n := e.(type) {
	case *java.Identifier:
		return n.FieldType != nil && n.FieldType.FlagsBitMap&16 == 0 && matcher.IsSameGoType(n.Type, n.FieldType.Type)
	case *java.FieldAccess:
		return n.Name.Element.FieldType != nil && n.Name.Element.FieldType.FlagsBitMap&16 == 0
	case *java.Parentheses:
		return minMaxNonconstant(n.Tree.Element)
	case *java.TypeCast:
		return minMaxNonconstant(n.Expr)
	case *java.Unary:
		return minMaxNonconstant(n.Operand)
	case *java.Binary:
		return minMaxNonconstant(n.Left) || minMaxNonconstant(n.Right)
	case *java.ArrayAccess:
		return true
	case *java.MethodInvocation:
		return n.MethodType != nil && n.MethodType.DeclaringType != nil && !matcher.IsOfClassType(n.MethodType.DeclaringType, "builtin")
	}
	return false
}
