/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package simplification

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	recipegolang "github.com/openrewrite/rewrite/rewrite-go/pkg/recipe/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/template"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// PreferSlicesSort replaces the typed sort helpers in Go 1.21+ modules.
type PreferSlicesSort struct{ recipe.ScanningBase }

func (r *PreferSlicesSort) Name() string {
	return "org.openrewrite.golang.codequality.PreferSlicesSort"
}
func (r *PreferSlicesSort) DisplayName() string { return "Prefer slices.Sort over sort type helpers" }
func (r *PreferSlicesSort) Description() string {
	return "Replace typed sort.Ints, sort.Strings, and sort.Float64s calls with slices.Sort in modules declaring Go 1.21 or later. Preserve older/unknown modules and generated, vendored or testdata sources. Supply explicit type arguments for untyped nil and preserve arguments and comments. The sort helpers themselves are not deprecated."
}
func (r *PreferSlicesSort) Tags() []string                            { return []string{"cleanup", "simplification"} }
func (r *PreferSlicesSort) InitialValue(*recipe.ExecutionContext) any { return newGoModuleVersions() }
func (r *PreferSlicesSort) Scanner(acc any) recipe.TreeVisitor {
	return visitor.Init(&goModuleScanner{acc: acc.(*goModuleVersions)})
}
func (r *PreferSlicesSort) Editor() recipe.TreeVisitor {
	return r.EditorWithData(newGoModuleVersions())
}
func (r *PreferSlicesSort) EditorWithData(acc any) recipe.TreeVisitor {
	return visitor.Init(&slicesSortVisitor{versions: acc.(*goModuleVersions)})
}

var slicesSortArg = template.Expr("slicesSortArg")
var slicesSortTemplate = template.ExpressionTemplate(fmt.Sprintf("slices.Sort(%s)", slicesSortArg)).Captures(slicesSortArg).Imports("slices").Build()
var slicesSortNilTemplates = map[string]*template.GoTemplate{}
var slicesSortMatchers = map[string]*matcher.MethodMatcher{}

func init() {
	for method, element := range map[string]string{"Ints": "int", "Strings": "string", "Float64s": "float64"} {
		slicesSortMatchers[method] = matcher.NewMethodMatcher("sort " + method + "(..)")
		slicesSortNilTemplates[method] = template.ExpressionTemplate(fmt.Sprintf("slices.Sort[[]%s](%s)", element, slicesSortArg)).Captures(slicesSortArg).Imports("slices").Build()
	}
}

type slicesSortNames struct {
	visitor.GoVisitor
	names, bound map[string]bool
}

func (v *slicesSortNames) VisitIdentifier(id *java.Identifier, p any) java.J {
	v.names[id.Name] = true
	if id.FieldType != nil {
		v.bound[id.Name] = true
	}
	return id
}

// Choose a file-wide fresh qualifier, or reuse an existing import only when it
// has no visible local bindings. Dot imports require separate usage analysis.
func slicesSortQualifier(cu *golang.CompilationUnit) (string, bool) {
	inv := &slicesSortNames{names: map[string]bool{}, bound: map[string]bool{}}
	visitor.Init(inv).Visit(cu, nil)
	existing := ""
	if cu.Imports != nil {
		for _, rp := range cu.Imports.Elements {
			imp := rp.Element
			if imp.Path() == "sort" && imp.Alias != nil && imp.Alias.Element.Name == "." {
				return "", false
			}
			if imp.Path() != "slices" {
				continue
			}
			existing = "slices"
			if imp.Alias != nil {
				existing = imp.Alias.Element.Name
			}
			if existing == "." || existing == "_" || inv.bound[existing] {
				return "", false
			}
		}
	}
	if existing != "" {
		return existing, false
	}
	q := "slices"
	for n := 1; inv.names[q]; n++ {
		q = "rewriteslices"
		if n > 1 {
			q += strconv.Itoa(n)
		}
	}
	return q, true
}

type slicesSortVisitor struct {
	visitor.GoVisitor
	versions           *goModuleVersions
	qualifier          string
	addImport, changed bool
}

func (v *slicesSortVisitor) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	if _, reason := v.versions.atLeast(cu.SourcePath, 21); reason != "" {
		return cu
	}
	path := "/" + strings.ReplaceAll(cu.SourcePath, "\\", "/")
	if strings.Contains(path, "/vendor/") || strings.Contains(path, "/testdata/") || httpContextGenerated(cu) {
		return cu
	}
	v.qualifier, v.addImport = slicesSortQualifier(cu)
	if v.qualifier == "" {
		return cu
	}
	v.changed = false
	result := v.GoVisitor.VisitCompilationUnit(cu, p)
	if v.changed {
		if v.addImport {
			var alias *string
			if v.qualifier != "slices" {
				q := v.qualifier
				alias = &q
			}
			recipegolang.MaybeAddImport(v, "slices", alias, false)
		}
		v.DoAfterVisit(recipe.Service[*recipegolang.ImportService](nil).RemoveUnusedImportsVisitor())
		v.DoAfterVisit(recipe.Service[*recipegolang.ImportService](nil).OrderImportsVisitor())
	}
	return result
}
func (v *slicesSortVisitor) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	mi = v.GoVisitor.VisitMethodInvocation(mi, p).(*java.MethodInvocation)
	if mi.Select == nil || len(mi.Arguments.Elements) != 1 {
		return mi
	}
	m := slicesSortMatchers[mi.Name.Name]
	if m == nil || !m.Matches(mi) {
		return mi
	}
	arg := mi.Arguments.Elements[0].Element
	tmpl := slicesSortTemplate
	if slicesSortNil(arg) {
		tmpl = slicesSortNilTemplates[mi.Name.Name]
	}
	next, ok := tmpl.Instantiate(template.NewMatchResult().Bind(slicesSortArg, arg)).(*java.MethodInvocation)
	if !ok || next.MethodType == nil {
		return mi
	}
	cp := *next
	cp.ID, cp.Prefix, cp.Markers = mi.ID, mi.Prefix, mi.Markers
	cp.Arguments = mi.Arguments
	name := *mi.Name
	name.Name = "Sort"
	name.Type = cp.MethodType
	cp.Name = &name
	sel := *cp.Select
	q := *(sel.Element.(*java.Identifier))
	q.Name = v.qualifier
	q.Prefix = mi.Select.Element.GetPrefix()
	sel.Element = &q
	sel.After = mi.Select.After
	cp.Select = &sel
	v.changed = true
	return &cp
}
func slicesSortNil(expr java.Expression) bool {
	for {
		parens, ok := expr.(*java.Parentheses)
		if !ok {
			break
		}
		expr = parens.Tree.Element.(java.Expression)
	}
	id, ok := expr.(*java.Identifier)
	return ok && id.Name == "nil" && id.FieldType == nil
}
