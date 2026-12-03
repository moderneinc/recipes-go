/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package simplification_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moderneinc/recipes-go/recipes/simplification"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
	"github.com/stretchr/testify/require"
)

func reviewSortCompile(t *testing.T, files map[string]string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/review\n\ngo 1.21\n"), 0600))
	for name, src := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(src), 0600))
	}
	cmd := exec.Command("go", "test", "./...")
	cmd.Dir = dir
	if tc := os.Getenv("REVIEW_GO_TOOLCHAIN"); tc != "" {
		cmd.Env = append(os.Environ(), "GOTOOLCHAIN="+tc)
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// Every input compiles. The transformed files must also compile.
func TestReviewSlicesSortBindingCompiles(t *testing.T) {
	cases := []struct{ name, source, other string }{
		{"nil-type-parameter", `package p;import "sort";func f[int any](){sort.Ints(nil)}`, ""},
		{"nil-sibling-type", `package p;import "sort";func f(){sort.Ints(nil)}`, `package p;type int string`},
		{"sibling-grouped-type", `package p;import "sort";func f(xs []int){sort.Ints(xs)}`, `package p;type(slices struct{};rewriteslices struct{})`},
		{"sibling-grouped-constant", `package p;import "sort";func f(xs []int){sort.Ints(xs)}`, `package p;const(slices=1;rewriteslices=2)`},
		{"sibling-function", `package p;import "sort";func f(xs []int){sort.Ints(xs)}`, `package p;func slices(){};func rewriteslices(){}`},
		{"nil-int-variable", `package p; import "sort"; func f(){int:=0;_ = int;sort.Ints(nil)}`, ""},
		{"nil-string-type", `package p; import "sort"; func f(){type string struct{};sort.Strings((nil))}`, ""},
		{"nil-float64-variable", `package p; import "sort"; func f(){float64:=0;_ = float64;sort.Float64s(nil)}`, ""},
		{"existing-alias-local-type", `package p; import("sort"; sl "slices");var _ = sl.IsSorted[[]int];func f(xs []int){type sl struct{};sort.Ints(xs)}`, ""},
		{"existing-alias-type-parameter", `package p; import("sort"; sl "slices");var _ = sl.IsSorted[[]int];func f[sl any](xs []int){sort.Ints(xs)}`, ""},
		{"sibling-package-variable", `package p; import "sort";func f(xs []int){sort.Ints(xs)}`, `package p;var slices=1`},
		{"sibling-fresh-alias-variable", `package p; import "sort";func f(xs []int){slices:=0;_=slices;sort.Ints(xs)}`, `package p;var rewriteslices=1`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			source := readDirSource(t, c.source)
			files := map[string]string{"main.go": source}
			if c.other != "" {
				files["other.go"] = c.other
			}
			out, err := reviewSortCompile(t, files)
			require.NoError(t, err, "original: %s", out)
			inputs := []parser.FileInput{{Path: "main.go", Content: source}}
			if c.other != "" {
				inputs = append(inputs, parser.FileInput{Path: "other.go", Content: c.other})
			}
			cus, err := parser.NewGoParser().ParsePackage(inputs)
			require.NoError(t, err)
			after := printer.Print(reviewSortApply(t, &simplification.PreferSlicesSort{}, cus)[0])
			t.Logf("transformed:\n%s", after)
			files["main.go"] = after
			out, err = reviewSortCompile(t, files)
			require.NoError(t, err, "transformed: %s", out)
		})
	}
}

// Exercise either revision using its public recipe lifecycle, scanning every supplied file.
func reviewSortApply(t *testing.T, r recipe.Recipe, cus []*golang.CompilationUnit) []*golang.CompilationUnit {
	t.Helper()
	ctx := recipe.NewExecutionContext()
	var acc any
	sr, scanning := r.(recipe.ScanningRecipe)
	if scanning {
		acc = sr.InitialValue(ctx)
		gm, err := parser.ParseGoModFile("go.mod", "module example.com/review\n\ngo 1.21\n")
		require.NoError(t, err)
		sr.Scanner(acc).Visit(gm, ctx)
		for _, cu := range cus {
			sr.Scanner(acc).Visit(cu, ctx)
		}
	}
	result := append([]*golang.CompilationUnit(nil), cus...)
	for i, cu := range result {
		v := r.Editor()
		if scanning {
			v = sr.EditorWithData(acc)
		}
		if v != nil {
			result[i] = visitor.DrainAfterVisits(v, v.Visit(cu, ctx), ctx).(*golang.CompilationUnit)
		}
	}
	for _, child := range r.RecipeList() {
		result = reviewSortApply(t, child, result)
	}
	return result
}

func TestReviewSlicesSortRuntimeAndComments(t *testing.T) {
	source := readDirSource(t, `package p
import("sort";"math";"testing")
type numbers []int
func TestWitness(t *testing.T) {
 xs:=numbers{3,-1,2}; sort.Ints(xs); if xs[0]!=-1||xs[2]!=3{t.Fatal(xs)}
 ss:=[]string{"z","a","世界",""};sort.Strings(ss);if ss[0]!=""||ss[1]!="a"{t.Fatal(ss)}
 fs:=[]float64{math.Inf(1),math.NaN(),math.Copysign(0,-1),2,math.Inf(-1),math.NaN(),0,-3}
 count:=0; produce:=func()[]float64{count++;return fs}
 sort /* receiver */ . /* method */ Float64s /* beforeargs */ ( /* argument */ produce() /* trailing */ )
 if count!=1||!math.IsNaN(fs[0])||!math.IsNaN(fs[1])||fs[2]!=math.Inf(-1)||fs[3]!=-3||fs[4]!=0||fs[5]!=0||fs[6]!=2||fs[7]!=math.Inf(1){t.Fatal(count,fs)}
 sort.Ints(/* nilwhy */ ((nil)))
 sort.Strings(nil);sort.Float64s(nil)
 {var nil []int;sort.Ints(nil)}
}`)
	out, err := reviewSortCompile(t, map[string]string{"main_test.go": source})
	require.NoError(t, err, "original: %s", out)
	cu, err := parser.NewGoParser().Parse("main_test.go", source)
	require.NoError(t, err)
	after := reviewSortApply(t, &simplification.PreferSlicesSort{}, []*golang.CompilationUnit{cu})[0]
	printed := printer.Print(after)
	require.NotEqual(t, source, printed)
	for _, comment := range []string{"/* receiver */", "/* method */", "/* beforeargs */", "/* argument */", "/* trailing */", "/* nilwhy */"} {
		require.Equal(t, 1, strings.Count(printed, comment), comment)
	}
	out, err = reviewSortCompile(t, map[string]string{"main_test.go": printed})
	require.NoError(t, err, "transformed: %s\n%s", out, printed)
	fresh, err := parser.NewGoParser().Parse("main_test.go", printed)
	require.NoError(t, err)
	require.Equal(t, readDirTypes(fresh), readDirTypes(after))
	require.Equal(t, source, printer.Print(cu))
	require.Same(t, after, reviewSortApply(t, &simplification.PreferSlicesSort{}, []*golang.CompilationUnit{after})[0])
}

func TestReviewSlicesSortModuleLifecycle(t *testing.T) {
	r := &simplification.PreferSlicesSort{}
	sr, ok := any(r).(recipe.ScanningRecipe)
	if !ok {
		t.Skip("base revision is not a scanning recipe")
	}
	for _, c := range []struct {
		name, root, nested, file string
		change                   bool
	}{
		{"patch", "1.21.0", "", "main.go", true},
		{"unknown", "", "", "main.go", false},
		{"old", "1.20", "", "main.go", false},
		{"nested-unknown", "1.27", "missing", "child/main.go", false},
		{"nested-old", "1.27", "1.20", "child/main.go", false},
		{"one-letter-old", "1.27", "1.20", "a/main.go", false},
		{"one-letter-unknown", "1.27", "missing", "a/main.go", false},
		{"one-letter-new", "1.20", "1.21", "a/main.go", true},
		{"nested-new", "1.20", "1.21", "child/main.go", true},
		{"sibling-prefix", "1.21", "1.20", "childish/main.go", true},
		{"vendor", "1.27", "", "vendor/x/main.go", false},
		{"testdata", "1.27", "", "testdata/main.go", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			source := readDirSource(t, `package p;import "sort";func f(xs []int){sort.Ints(xs)}`)
			cu, err := parser.NewGoParser().Parse(c.file, source)
			require.NoError(t, err)
			ctx := recipe.NewExecutionContext()
			acc := sr.InitialValue(ctx)
			scanner := sr.Scanner(acc)
			require.Same(t, cu, scanner.Visit(cu, ctx))
			for _, m := range []struct{ path, version string }{{"child/go.mod", c.nested}, {"go.mod", c.root}} {
				if m.path == "child/go.mod" && m.version == "" {
					continue
				}
				text := "module example.com/review\n"
				if m.version != "" && m.version != "missing" {
					text += "\ngo " + m.version + "\n"
				}
				modPath := m.path
				if m.path == "child/go.mod" && strings.HasPrefix(c.file, "a/") {
					modPath = "a/go.mod"
				}
				gm, err := parser.ParseGoModFile(modPath, text)
				require.NoError(t, err)
				require.Same(t, gm, scanner.Visit(gm, ctx))
			}
			editor := sr.EditorWithData(acc)
			after := visitor.DrainAfterVisits(editor, editor.Visit(cu, ctx), ctx).(*golang.CompilationUnit)
			if c.change {
				require.Contains(t, printer.Print(after), "slices.Sort(xs)")
			} else {
				require.Same(t, cu, after)
			}
			// Fresh accumulators on the same recipe must not retain the successful scan.
			empty := sr.EditorWithData(sr.InitialValue(recipe.NewExecutionContext()))
			require.Same(t, cu, empty.Visit(cu, ctx))
		})
	}
}

// A shadowing type alias can also redirect the replacement to an unrelated method.
func TestReviewSlicesSortTypeAliasRuntime(t *testing.T) {
	source := readDirSource(t, `package p
import("sort";sl "slices";"testing")
var _=sl.IsSorted[[]int]
type fake []int
func (xs fake) Sort(){xs[0]=99}
func f(xs []int){type sl = fake;sort.Ints(xs)}
func TestBehavior(t *testing.T){xs:=[]int{2,1};f(xs);if xs[0]!=1||xs[1]!=2{t.Fatal(xs)}}`)
	out, err := reviewSortCompile(t, map[string]string{"main_test.go": source})
	require.NoError(t, err, "original: %s", out)
	cu, err := parser.NewGoParser().Parse("main_test.go", source)
	require.NoError(t, err)
	after := printer.Print(reviewSortApply(t, &simplification.PreferSlicesSort{}, []*golang.CompilationUnit{cu})[0])
	t.Logf("transformed:\n%s", after)
	out, err = reviewSortCompile(t, map[string]string{"main_test.go": after})
	require.NoError(t, err, "transformed: %s", out)
}
