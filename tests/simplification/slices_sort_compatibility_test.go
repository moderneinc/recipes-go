/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package simplification_test

import (
	"fmt"
	"github.com/moderneinc/recipes-go/recipes/simplification"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestSlicesSortPreservesUnsupportedModuleVersions(t *testing.T) {
	for _, m := range []struct{ name, typ string }{{"Ints", "int"}, {"Strings", "string"}, {"Float64s", "float64"}} {
		source := readDirSource(t, fmt.Sprintf(`package p; import "sort"; func f(s []%s){sort.%s(s)}`, m.typ, m.name))
		for _, version := range []string{"1.12", "1.20", ""} {
			t.Run(m.name+"/"+version, func(t *testing.T) {
				mod := "module example.com/p\n"
				if version != "" {
					mod += "\ngo " + version + "\n"
				}
				test.NewRecipeSpec().WithRecipe(&simplification.PreferSlicesSort{}).RewriteRun(t,
					test.GoProject("app", test.GoMod(mod), test.Golang(source)))
			})
		}
		t.Run(m.name+"/no-module", func(t *testing.T) {
			test.NewRecipeSpec().WithRecipe(&simplification.PreferSlicesSort{}).RewriteRun(t, test.Golang(source))
		})
	}
}
func TestSlicesSortPreservesNearestModuleAndVendor(t *testing.T) {
	source := readDirSource(t, `package p; import "sort";func f(s []int){sort.Ints(s)}`)
	t.Run("nested-old", func(t *testing.T) {
		test.NewRecipeSpec().WithRecipe(&simplification.PreferSlicesSort{}).RewriteRun(t,
			test.GoProject("root", test.GoMod("module example.com/root\n\ngo 1.25\n")),
			test.GoProject("root/legacy", test.GoMod("module example.com/legacy\n\ngo 1.20\n").WithPath("legacy/go.mod"), test.Golang(source).WithPath("legacy/main.go")))
	})
	t.Run("vendor", func(t *testing.T) {
		test.NewRecipeSpec().WithRecipe(&simplification.PreferSlicesSort{}).RewriteRun(t,
			test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.25\n"), test.Golang(source).WithPath("vendor/example.com/dep/main.go")))
	})
}
func TestSlicesSortInstantiatesUntypedNil(t *testing.T) {
	for _, m := range []struct{ name, typ string }{{"Ints", "int"}, {"Strings", "string"}, {"Float64s", "float64"}} {
		t.Run(m.name, func(t *testing.T) {
			before := readDirSource(t, fmt.Sprintf(`package p; import "sort";func f(){sort.%s(nil)}`, m.name))
			after := readDirSource(t, fmt.Sprintf(`package p; import ("slices");func f(){slices.Sort[[]%s](nil)}`, m.typ))
			test.NewRecipeSpec().WithRecipe(&simplification.PreferSlicesSort{}).RewriteRun(t,
				test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.21\n"), test.Golang(before, after)))
		})
	}
}

func TestSlicesSortPreservesNilSyntax(t *testing.T) {
	for _, arg := range []string{"(nil)", "((nil))", "/* why */ nil", "(/* why */ nil)"} {
		t.Run(arg, func(t *testing.T) {
			before := readDirSource(t, `package p; import "sort";func f(){sort.Ints(`+arg+`)}`)
			after := readDirSource(t, `package p; import ("slices");func f(){slices.Sort[[]int](`+arg+`)}`)
			test.NewRecipeSpec().WithRecipe(&simplification.PreferSlicesSort{}).RewriteRun(t,
				test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.21\n"), test.Golang(before, after)))
		})
	}
}
func TestSlicesSortImportAliases(t *testing.T) {
	before := readDirSource(t, `package p; import legacy "sort";func f(s []int){legacy.Ints(s)}`)
	after := readDirSource(t, `package p; import ("slices");func f(s []int){slices.Sort(s)}`)
	test.NewRecipeSpec().WithRecipe(&simplification.PreferSlicesSort{}).RewriteRun(t,
		test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.21\n"), test.Golang(before, after)))
}

func TestSlicesSortImportHygieneAndTypedOwner(t *testing.T) {
	cases := []struct{ name, before, after string }{
		{"existing-alias", `package p;import("sort";sl "slices");func f(s []int){sort.Ints(s);_=sl.IsSorted(s)}`, `package p;import(sl "slices");func f(s []int){sl.Sort(s);_=sl.IsSorted(s)}`},
		{"local-collision", `package p;import "sort";func f(s []int){slices:=1;_=slices;sort.Ints(s)}`, `package p;import(rewriteslices "slices");func f(s []int){slices:=1;_=slices;rewriteslices.Sort(s)}`},
		{"shadowed-sort", `package p;type sorter struct{};func(sorter)Ints([]int){};func f(s []int){sort:=sorter{};sort.Ints(s)}`, ""},
		{"dot-sort", `package p;import . "sort";func f(s []int){Ints(s)}`, ""},
		{"shadowed-slices", `package p;import("sort";"slices");func f(s []int){_=slices.IsSorted(s);{slices:=0;_=slices;sort.Ints(s)}}`, ""},
		{"method-value-retains-import", `package p;import "sort";var saved=sort.Ints;func f(s []int){sort.Ints(s)}`, `package p;import("slices";"sort");var saved=sort.Ints;func f(s []int){slices.Sort(s)}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before := readDirSource(t, c.before)
			spec := test.Golang(before)
			if c.after != "" {
				spec = test.Golang(before, readDirSource(t, c.after))
			}
			test.NewRecipeSpec().WithRecipe(&simplification.PreferSlicesSort{}).RewriteRun(t, test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.21\n"), spec))
		})
	}
}
func TestSlicesSortHeldSources(t *testing.T) {
	source := readDirSource(t, `package p;import "sort";func f(s []int){sort.Ints(s)}`)
	for _, path := range []string{"testdata/fixture.go", "vendor/x/main.go"} {
		t.Run(path, func(t *testing.T) {
			test.NewRecipeSpec().WithRecipe(&simplification.PreferSlicesSort{}).RewriteRun(t, test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.21\n"), test.Golang(source).WithPath(path)))
		})
	}
	test.NewRecipeSpec().WithRecipe(&simplification.PreferSlicesSort{}).RewriteRun(t, test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.21\n"), test.Golang("// Code generated by generator. DO NOT EDIT.\n"+source)))
}
func TestSlicesSortNewNestedModule(t *testing.T) {
	before := readDirSource(t, `package p;import "sort";func f(s []int){sort.Ints(s)}`)
	after := readDirSource(t, `package p;import("slices");func f(s []int){slices.Sort(s)}`)
	test.NewRecipeSpec().WithRecipe(&simplification.PreferSlicesSort{}).RewriteRun(t,
		test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.20\n"), test.Golang(before)),
		test.GoProject("app/new", test.GoMod("module example.com/new\n\ngo 1.21\n").WithPath("new/go.mod"), test.Golang(before, after).WithPath("new/main.go")))
}

func applySlicesSort(t *testing.T, cu *golang.CompilationUnit) *golang.CompilationUnit {
	t.Helper()
	r := &simplification.PreferSlicesSort{}
	ctx := recipe.NewExecutionContext()
	acc := r.InitialValue(ctx)
	gm, err := parser.ParseGoModFile("go.mod", "module example.com/app\n\ngo 1.21\n")
	require.NoError(t, err)
	scanner := r.Scanner(acc)
	scanner.Visit(gm, ctx)
	scanner.Visit(cu, ctx)
	v := r.EditorWithData(acc)
	return visitor.DrainAfterVisits(v, v.Visit(cu, ctx), ctx).(*golang.CompilationUnit)
}
func TestSlicesSortAttributionAndImmutability(t *testing.T) {
	for _, source := range []string{
		`package p;import "sort";func f(s []int){sort.Ints(s)}`,
		`package p;import "sort";type numbers []int;func f(s numbers){sort.Ints(s)}`,
		`package p;import "sort";func f(s []string){sort.Strings(s)}`,
		`package p;import "sort";func f(s []float64){sort.Float64s(s)}`,
		`package p;import "sort";func f(){sort.Ints((nil));sort.Strings(nil);sort.Float64s(nil)}`,
	} {
		t.Run(source, func(t *testing.T) {
			t.Parallel()
			source = readDirSource(t, source)
			cu, err := parser.NewGoParser().Parse("main.go", source)
			require.NoError(t, err)
			types := readDirTypes(cu)
			after := applySlicesSort(t, cu)
			require.NotEqual(t, source, printer.Print(after))
			fresh, err := parser.NewGoParser().Parse("main.go", printer.Print(after))
			require.NoError(t, err)
			require.Equal(t, readDirTypes(fresh), readDirTypes(after))
			require.Equal(t, source, printer.Print(cu))
			require.Equal(t, types, readDirTypes(cu))
			require.Same(t, after, applySlicesSort(t, after))
		})
	}
}

func TestSlicesSortSingleLetterNestedModule(t *testing.T) {
	for _, c := range []struct {
		root, nested string
		changed      bool
	}{
		{"1.25", "1.20", false}, {"1.20", "1.21", true}, {"1.25", "", false},
	} {
		t.Run(c.root+"/"+c.nested, func(t *testing.T) {
			source := readDirSource(t, `package p;import "sort";func f(s []int){sort.Ints(s)}`)
			cu, err := parser.NewGoParser().Parse("a/main.go", source)
			require.NoError(t, err)
			for i := 0; i < 100; i++ {
				r := &simplification.PreferSlicesSort{}
				ctx := recipe.NewExecutionContext()
				acc := r.InitialValue(ctx)
				scanner := r.Scanner(acc)
				nested := "module example.com/nested\n"
				if c.nested != "" {
					nested += "go " + c.nested + "\n"
				}
				for path, content := range map[string]string{"go.mod": "module example.com/root\ngo " + c.root + "\n", "a/go.mod": nested} {
					gm, err := parser.ParseGoModFile(path, content)
					require.NoError(t, err)
					scanner.Visit(gm, ctx)
				}
				v := r.EditorWithData(acc)
				out := visitor.DrainAfterVisits(v, v.Visit(cu, ctx), ctx)
				require.Equal(t, c.changed, printer.Print(out) != source, "a/ must outrank root . on every map iteration")
			}
		})
	}
}
