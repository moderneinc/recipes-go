/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package style_test

import (
	"github.com/moderneinc/recipes-go/recipes/style"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
	"github.com/stretchr/testify/require"
	"go/format"
	"strings"
	"testing"
)

func mapClearSource(t *testing.T, s string) string {
	t.Helper()
	b, e := format.Source([]byte(s))
	require.NoError(t, e)
	return string(b)
}
func TestMapClearSemanticHolds(t *testing.T) {
	for _, c := range []struct{ name, source string }{
		{"different-map", `package p;func f(m,n map[string]int){for k:=range m{delete(n,k)}}`},
		{"different-key", `package p;func f(m map[string]int){for k:=range m{delete(m,k+"x")}}`},
		{"constant-key", `package p;func f(m map[string]int){for range m{delete(m,"x")}}`},
		{"assigned-key", `package p;func f(m map[string]int)string{var k string;for k=range m{delete(m,k)};return k}`},
		{"assigned-value", `package p;func f(m map[string]int)int{var k string;var v int;for k,v=range m{delete(m,k)};return v}`},
		{"shadowed-delete", `package p;func delete(m map[string]int,k string){};func f(m map[string]int){for k:=range m{delete(m,k)}}`},
		{"shadowed-clear", `package p;func f(m map[string]int){clear:=func(map[string]int){};_=clear;for k:=range m{delete(m,k)}}`},
		{"type-clear", `package p;type clear int;func f(m map[string]int){for k:=range m{delete(m,k)}}`},
		{"float", `package p;func f(m map[float64]int){for k:=range m{delete(m,k)}}`},
		{"complex", `package p;func f(m map[complex128]int){for k:=range m{delete(m,k)}}`},
		{"interface", `package p;func f(m map[any]int){for k:=range m{delete(m,k)}}`},
		{"struct-float", `package p;func f(m map[struct{X float64}]int){for k:=range m{delete(m,k)}}`},
		{"array-float", `package p;func f(m map[[1]float64]int){for k:=range m{delete(m,k)}}`},
		{"generic", `package p;func f[K comparable](m map[K]int){for k:=range m{delete(m,k)}}`},
		{"repeat-evaluation", `package p;var n int;func get()map[string]int{n++;return nil};func f(){for k:=range get(){delete(get(),k)}}`},
		{"different-field", `package p;type S struct{m,n map[string]int};func f(s S){for k:=range s.m{delete(s.n,k)}}`},
		{"different-receiver", `package p;type S struct{m map[string]int};func f(s,t S){for k:=range s.m{delete(t.m,k)}}`},
		{"comment", `package p;func f(m map[string]int){for k:=range m{/* keep why */delete(m,k)}}`},
		{"extra-statement", `package p;func f(m map[string]int){for k:=range m{println(k);delete(m,k)}}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			test.NewRecipeSpec().WithRecipe(&style.FindMapRangeClear{}).RewriteRun(t, test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.21\n"), test.Golang(mapClearSource(t, c.source))))
		})
	}
}
func TestMapClearVersionHolds(t *testing.T) {
	src := mapClearSource(t, `package p;func f(m map[string]int){for k:=range m{delete(m,k)}}`)
	for _, ver := range []string{"1.20", "", "1.21rc1"} {
		t.Run(ver, func(t *testing.T) {
			mod := "module example.com/app\n"
			if ver != "" {
				mod += "go " + ver + "\n"
			}
			test.NewRecipeSpec().WithRecipe(&style.FindMapRangeClear{}).RewriteRun(t, test.GoProject("app", test.GoMod(mod), test.Golang(src)))
		})
	}
	test.NewRecipeSpec().WithRecipe(&style.FindMapRangeClear{}).RewriteRun(t, test.Golang(src))
}
func TestMapClearPositive(t *testing.T) {
	for _, typ := range []string{"string", "int", "uint64", "bool", "byte", "rune"} {
		t.Run(typ, func(t *testing.T) {
			before := mapClearSource(t, `package p;func f(m map[`+typ+`]int){for k:=range m{delete(m,k)}}`)
			after := mapClearSource(t, `package p;func f(m map[`+typ+`]int){
clear(m)
}`)
			test.NewRecipeSpec().WithRecipe(&style.FindMapRangeClear{}).RewriteRun(t, test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.21\n"), test.Golang(before, after)))
		})
	}
}

func applyMapClear(t *testing.T, cu *golang.CompilationUnit, modules map[string]string, siblings ...*golang.CompilationUnit) (*golang.CompilationUnit, []style.MapRangeClearRow) {
	t.Helper()
	r := &style.FindMapRangeClear{}
	ctx := recipe.NewExecutionContext()
	store := recipe.NewInMemoryDataTableStore()
	ctx.PutMessage(recipe.DataTableStoreKey, store)
	acc := r.InitialValue(ctx)
	scan := r.Scanner(acc)
	for file, ver := range modules {
		gm, e := parser.ParseGoModFile(file, "module example.com/app\ngo "+ver+"\n")
		require.NoError(t, e)
		require.Same(t, gm, scan.Visit(gm, ctx))
	}
	for _, s := range append(siblings, cu) {
		require.Same(t, s, scan.Visit(s, ctx))
	}
	v := r.EditorWithData(acc)
	out := visitor.DrainAfterVisits(v, v.Visit(cu, ctx), ctx).(*golang.CompilationUnit)
	var rows []style.MapRangeClearRow
	for _, row := range store.GetRows(r.DataTables()[0].Name, "") {
		rows = append(rows, row.(style.MapRangeClearRow))
	}
	return out, rows
}
func TestMapClearModuleAndSourceBoundaries(t *testing.T) {
	source := mapClearSource(t, `package p;func f(m map[string]int){for k:=range m{delete(m,k)}}`)
	for _, c := range []struct {
		name, path, source string
		mods               map[string]string
	}{
		{"old-nested", "a/f.go", source, map[string]string{"go.mod": "1.25", "a/go.mod": "1.20"}},
		{"vendor", "vendor/x/f.go", source, map[string]string{"go.mod": "1.21"}},
		{"testdata", "testdata/f.go", source, map[string]string{"go.mod": "1.21"}},
		{"generated", "f.go", "// Code generated by gen. DO NOT EDIT.\n" + source, map[string]string{"go.mod": "1.21"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			cu, e := parser.NewGoParser().Parse(c.path, c.source)
			require.NoError(t, e)
			for i := 0; i < 20; i++ {
				out, rows := applyMapClear(t, cu, c.mods)
				require.Same(t, cu, out)
				require.Len(t, rows, 1)
				require.False(t, rows[0].Eligible)
				require.NotEmpty(t, rows[0].Reason)
			}
		})
	}
	cu, e := parser.NewGoParser().Parse("a/f.go", source)
	require.NoError(t, e)
	out, rows := applyMapClear(t, cu, map[string]string{"go.mod": "1.20", "a/go.mod": "1.21"})
	require.NotSame(t, cu, out)
	require.True(t, rows[0].Eligible)
}
func TestMapClearSiblingShadowing(t *testing.T) {
	for _, decl := range []string{"func clear(map[string]int) {}", "var clear = 1", "const clear = 1", "type clear int", "type (clear int)"} {
		t.Run(decl, func(t *testing.T) {
			cu, e := parser.NewGoParser().Parse("f.go", mapClearSource(t, `package p;func f(m map[string]int){for k:=range m{delete(m,k)}}`))
			require.NoError(t, e)
			sibling, e := parser.NewGoParser().Parse("s.go", "package p;"+decl)
			require.NoError(t, e)
			out, rows := applyMapClear(t, cu, map[string]string{"go.mod": "1.21"}, sibling)
			require.Same(t, cu, out)
			require.Contains(t, rows[0].Reason, "shadowed")
		})
	}
}
func TestMapClearTypedOutputAndIdentity(t *testing.T) {
	for _, source := range []string{
		`package p;func f(m map[string]int){for k:=range m{delete(m,k)}}`,
		`package p;type S struct{m map[string]int};func f(s *S){for k:=range s.m{delete(s.m,k)}}`,
		`package p;func f(m map[uint64]any){for k,_:=range m{delete(m,k)}}`,
		`package p;func f(m map[*int]int){for k:=range m{delete(m,k)}}`,
		`package p;func f(m map[bool]int){clear(m);for k:=range m{delete(m,k)}}`,
		`package p;func f(m map[string]int){
// clear all entries
for k:=range m{delete(m,k)}
}`,
	} {
		t.Run(source, func(t *testing.T) {
			source = mapClearSource(t, source)
			cu, e := parser.NewGoParser().Parse("f.go", source)
			require.NoError(t, e)
			before := mapClearTypes(cu)
			after, rows := applyMapClear(t, cu, map[string]string{"go.mod": "1.21"})
			require.Len(t, rows, 1)
			require.True(t, rows[0].Eligible, rows[0].Reason)
			require.NotSame(t, cu, after)
			require.Equal(t, source, printer.Print(cu))
			require.Equal(t, before, mapClearTypes(cu))
			fresh, e := parser.NewGoParser().Parse("f.go", printer.Print(after))
			require.NoError(t, e)
			require.Equal(t, mapClearTypes(fresh), mapClearTypes(after))
			again, rows := applyMapClear(t, after, map[string]string{"go.mod": "1.21"})
			require.Same(t, after, again)
			require.Empty(t, rows)
		})
	}
}

type mapClearTypeCollector struct {
	visitor.GoVisitor
	types []string
}

func (v *mapClearTypeCollector) VisitMethodInvocation(m *java.MethodInvocation, p any) java.J {
	if m.Name.Name == "clear" {
		v.types = append(v.types, mapClearSignature(m.MethodType), mapClearSignature(m.Name.Type))
	}
	return v.GoVisitor.VisitMethodInvocation(m, p)
}
func mapClearSignature(t java.JavaType) string {
	switch n := t.(type) {
	case *java.JavaTypeMethod:
		if n == nil {
			return "unknown"
		}
		var params []string
		for _, p := range n.ParameterTypes {
			params = append(params, mapClearSignature(p))
		}
		return matcher.GetFullyQualifiedName(n.DeclaringType) + "." + n.Name + "(" + strings.Join(params, ",") + ")->" + mapClearSignature(n.ReturnType)
	case *java.JavaTypeParameterized:
		var params []string
		for _, p := range n.TypeParameters {
			params = append(params, mapClearSignature(p))
		}
		return matcher.GetFullyQualifiedName(n.Type) + "[" + strings.Join(params, ",") + "]"
	case *java.JavaTypePrimitive:
		return n.Keyword
	default:
		return matcher.GetFullyQualifiedName(t)
	}
}
func mapClearTypes(cu *golang.CompilationUnit) []string {
	v := &mapClearTypeCollector{}
	visitor.Init(v).Visit(cu, nil)
	return v.types
}

// Single-file attribution resolves the builtin when a shadowing package
// declaration lives in another file. The scan must reconcile that context.
func TestMapClearSiblingDelete(t *testing.T) {
	cu, e := parser.NewGoParser().Parse("f.go", mapClearSource(t, `package p;func f(m map[string]int){for k:=range m{delete(m,k)}}`))
	require.NoError(t, e)
	for _, decl := range []string{"func delete(map[string]int,string){}", "var delete = func(map[string]int,string){}", "var (delete = func(map[string]int,string){})"} {
		sibling, e := parser.NewGoParser().Parse("s.go", "package p;"+decl)
		require.NoError(t, e)
		out, rows := applyMapClear(t, cu, map[string]string{"go.mod": "1.21"}, sibling)
		require.Same(t, cu, out)
		require.Len(t, rows, 1)
		require.Contains(t, rows[0].Reason, "delete")
	}
}
