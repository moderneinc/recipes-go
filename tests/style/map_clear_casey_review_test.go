/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package style_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/moderneinc/recipes-go/recipes/style"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
	"github.com/stretchr/testify/require"
)

// Independent review of production head 545b873. This does not import or change
// the baseline-characterization expectations on assessment/go-map-clear-casey.
func caseyParse(t *testing.T, file, source string) *golang.CompilationUnit {
	t.Helper()
	cu, err := parser.NewGoParser().Parse(file, mapClearSource(t, source))
	require.NoError(t, err)
	return cu
}

// Run the real scan/editor pipeline, including a valid module with no go directive.
func caseyApply(t *testing.T, cu *golang.CompilationUnit, modules map[string]string, siblings ...*golang.CompilationUnit) (*golang.CompilationUnit, []style.MapRangeClearRow) {
	t.Helper()
	r := &style.FindMapRangeClear{}
	ctx := recipe.NewExecutionContext()
	store := recipe.NewInMemoryDataTableStore()
	ctx.PutMessage(recipe.DataTableStoreKey, store)
	acc := r.InitialValue(ctx)
	scan := r.Scanner(acc)
	for file, ver := range modules {
		source := "module example.com/review\n"
		if ver != "" {
			source += "go " + ver + "\n"
		}
		gm, err := parser.ParseGoModFile(file, source)
		require.NoError(t, err)
		require.Same(t, gm, scan.Visit(gm, ctx))
	}
	for _, source := range append(siblings, cu) {
		require.Same(t, source, scan.Visit(source, ctx))
	}
	editor := r.EditorWithData(acc)
	out := visitor.DrainAfterVisits(editor, editor.Visit(cu, ctx), ctx).(*golang.CompilationUnit)
	var rows []style.MapRangeClearRow
	for _, row := range store.GetRows(r.DataTables()[0].Name, "") {
		rows = append(rows, row.(style.MapRangeClearRow))
	}
	return out, rows
}

const caseyLoop = `package p;func f(m map[string]int){for k:=range m{delete(m,k)}}`

func TestCaseyMapClearSiblingDeclarations(t *testing.T) {
	for _, name := range []string{"clear", "delete"} {
		signature := "func(map[string]int)"
		if name == "delete" {
			signature = "func(map[string]int,string)"
		}
		declarations := []string{
			"func " + name + signature[4:] + " {}",
			"var " + name + " = " + signature + " {}",
			"var (other = 1; " + name + " = " + signature + " {})",
			"var other, " + name + " = 1, " + signature + " {}",
			"var (other, " + name + " = 1, " + signature + " {})",
		}
		if name == "clear" {
			declarations = append(declarations, "const (other = 1; clear = 2)", "type (other int; clear int)")
		}
		for _, decl := range declarations {
			t.Run(name+"/"+decl, func(t *testing.T) {
				cu := caseyParse(t, "pkg/f.go", caseyLoop)
				sibling := caseyParse(t, "pkg/s.go", "package p;"+decl)
				out, rows := caseyApply(t, cu, map[string]string{"go.mod": "1.21"}, sibling)
				require.Same(t, cu, out)
				require.Len(t, rows, 1)
				require.False(t, rows[0].Eligible)
				require.Contains(t, rows[0].Reason, name)
				// An unrelated package/directory must not poison the scanned package.
				for _, other := range []*golang.CompilationUnit{
					caseyParse(t, "other/s.go", "package p;"+decl),
					caseyParse(t, "pkg/s_test.go", "package p_test;"+decl),
				} {
					out, rows = caseyApply(t, cu, map[string]string{"go.mod": "1.21"}, other)
					require.NotSame(t, cu, out)
					require.True(t, rows[0].Eligible, rows[0].Reason)
				}
			})
		}
	}
}

// Fresh parser identities are the positive control. Equal descriptor content
// alone must never substitute for object identity on a partially attributed LST.
type caseyAttribution struct {
	visitor.GoVisitor
	change string
}

func (v *caseyAttribution) VisitMethodInvocation(call *java.MethodInvocation, p any) java.J {
	if call.Name.Name != "delete" {
		return v.GoVisitor.VisitMethodInvocation(call, p)
	}
	copyCall := *call
	switch v.change {
	case "missing-builtin":
		copyCall.MethodType = nil
	case "non-builtin":
		mt := *call.MethodType
		mt.DeclaringType = &java.JavaTypeClass{FullyQualifiedName: "example.com/p"}
		copyCall.MethodType = &mt
	default:
		index := 0
		if strings.Contains(v.change, "key") {
			index = 1
		}
		id := *call.Arguments.Elements[index].Element.(*java.Identifier)
		if strings.HasPrefix(v.change, "missing") {
			id.FieldType = nil
		} else {
			field := *id.FieldType
			id.FieldType = &field
		}
		copyCall.Arguments.Elements = append([]java.RightPadded[java.Expression](nil), call.Arguments.Elements...)
		copyCall.Arguments.Elements[index].Element = &id
	}
	return &copyCall
}
func TestCaseyMapClearBindingAndBuiltinProof(t *testing.T) {
	for _, change := range []string{"equal-map-descriptor", "equal-key-descriptor", "missing-map", "missing-key", "missing-builtin", "non-builtin"} {
		t.Run(change, func(t *testing.T) {
			original := caseyParse(t, "f.go", caseyLoop)
			damaged := visitor.Init(&caseyAttribution{change: change}).Visit(original, nil).(*golang.CompilationUnit)
			require.Equal(t, printer.Print(original), printer.Print(damaged))
			out, rows := caseyApply(t, damaged, map[string]string{"go.mod": "1.21"})
			require.Same(t, damaged, out)
			require.Len(t, rows, 1)
			require.False(t, rows[0].Eligible)
			require.NotEmpty(t, rows[0].Reason)
			positive, rows := caseyApply(t, original, map[string]string{"go.mod": "1.21"})
			require.NotSame(t, original, positive)
			require.True(t, rows[0].Eligible)
		})
	}
}

func TestCaseyMapClearConservativeKeys(t *testing.T) {
	for _, key := range []string{"float32", "float64", "complex64", "any", "*float64", "**float64", "*any", "[0]float64", "[2]int", "struct{X int}", "chan int"} {
		t.Run(key, func(t *testing.T) {
			cu := caseyParse(t, "f.go", `package p;func f(m map[`+key+`]int){for k:=range m{delete(m,k)}}`)
			out, rows := caseyApply(t, cu, map[string]string{"go.mod": "1.21"})
			require.Same(t, cu, out)
			require.False(t, rows[0].Eligible)
			require.Contains(t, rows[0].Reason, "reflexive")
		})
	}
	for _, source := range []string{
		`package p;type M map[string]int;func f(m M){for k:=range m{delete(m,k)}}`,
		`package p;type K string;func f(m map[K]int){for k:=range m{delete(m,k)}}`,
		`package p;func f[K ~string](m map[K]int){for k:=range m{delete(m,k)}}`,
	} {
		cu := caseyParse(t, "f.go", source)
		out, rows := caseyApply(t, cu, map[string]string{"go.mod": "1.21"})
		require.Same(t, cu, out)
		require.False(t, rows[0].Eligible)
	}
}

func TestCaseyMapClearModulePrecedence(t *testing.T) {
	for _, c := range []struct {
		name, file string
		modules    map[string]string
		version    string
		eligible   bool
	}{
		{"unknown-child", "a/b/f.go", map[string]string{"go.mod": "1.27", "a/go.mod": ""}, "", false},
		{"old-grandchild", "a/b/f.go", map[string]string{"go.mod": "1.27", "a/go.mod": "1.25", "a/b/go.mod": "1.20"}, "1.20", false},
		{"prefix-is-not-parent", "ab/f.go", map[string]string{"go.mod": "1.20", "a/go.mod": "1.27"}, "1.20", false},
		{"new-child", "a/b/f.go", map[string]string{"go.mod": "1.20", "a/go.mod": "1.21.0"}, "1.21.0", true},
		{"windows", "a\\b\\f.go", map[string]string{"go.mod": "1.27", "a\\go.mod": "1.20"}, "1.20", false},
		{"no-parent", "other/f.go", map[string]string{"a/go.mod": "1.27"}, "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			cu := caseyParse(t, c.file, caseyLoop)
			for i := 0; i < 12; i++ {
				out, rows := caseyApply(t, cu, c.modules)
				require.Len(t, rows, 1)
				require.Equal(t, c.version, rows[0].ModuleGoVersion)
				require.Equal(t, c.eligible, rows[0].Eligible, rows[0].Reason)
				if !c.eligible {
					require.Same(t, cu, out)
				}
			}
		})
	}
}

func TestCaseyMapClearCommentsAndLocalShadowing(t *testing.T) {
	for _, loop := range []string{
		`for k := range /* range evidence */ m {delete(m,k)}`,
		`for k := range m {delete(/* target evidence */ m,k)}`,
		`for k := range m {delete(m,/* key evidence */ k)}`,
		"for k := range m {delete(m,k) // trailing evidence\n}",
		"for k := range m {delete(m,k)\n// closing evidence\n}",
	} {
		cu := caseyParse(t, "f.go", "package p;func f(m map[string]int){"+loop+"}")
		out, rows := caseyApply(t, cu, map[string]string{"go.mod": "1.21"})
		require.Same(t, cu, out)
		require.Contains(t, rows[0].Reason, "comments")
	}
	for _, source := range []string{
		`package p;func f(m map[string]int,clear func(map[string]int)){for k:=range m{delete(m,k)}}`,
		`package p;func f(m map[string]int)(clear int){for k:=range m{delete(m,k)};return}`,
		`package p;func f(m map[string]int){if clear:=1;clear>0{for k:=range m{delete(m,k)}}}`,
		`package p;func f(m map[string]int){var(clear=1);_=clear;for k:=range m{delete(m,k)}}`,
		`package p;func f(m map[string]int){func(clear int){for k:=range m{delete(m,k)}}(1)}`,
	} {
		cu := caseyParse(t, "f.go", source)
		out, rows := caseyApply(t, cu, map[string]string{"go.mod": "1.21"})
		require.Same(t, cu, out)
		require.Contains(t, rows[0].Reason, "clear")
	}
}

type caseyCalls struct {
	visitor.GoVisitor
	calls []*java.MethodInvocation
}

func (v *caseyCalls) VisitMethodInvocation(call *java.MethodInvocation, p any) java.J {
	v.calls = append(v.calls, call)
	return v.GoVisitor.VisitMethodInvocation(call, p)
}
func caseySingleCall(t *testing.T, cu *golang.CompilationUnit) *java.MethodInvocation {
	t.Helper()
	v := &caseyCalls{}
	visitor.Init(v).Visit(cu, nil)
	require.Len(t, v.calls, 1)
	return v.calls[0]
}

func TestCaseyMapClearTemplateIsolation(t *testing.T) {
	var outputs []*golang.CompilationUnit
	var signatures [][]string
	for _, typ := range []string{"map[string]int", "map[uint64][]byte", "map[bool]chan int", "map[*int]struct{X float64}", "map[string]int"} {
		cu := caseyParse(t, "f.go", `package p;func f(m `+typ+`){for k:=range m{delete(m,k)}}`)
		before := printer.Print(cu)
		originalCall := caseySingleCall(t, cu)
		originalSignature := mapClearSignature(originalCall.MethodType)
		originalNameSignature := mapClearSignature(originalCall.Name.Type)
		out, rows := caseyApply(t, cu, map[string]string{"go.mod": "1.21"})
		require.True(t, rows[0].Eligible, rows[0].Reason)
		require.Equal(t, before, printer.Print(cu))
		require.Same(t, originalCall, caseySingleCall(t, cu))
		require.Equal(t, originalSignature, mapClearSignature(originalCall.MethodType))
		require.Equal(t, originalNameSignature, mapClearSignature(originalCall.Name.Type))
		emitted := caseySingleCall(t, out)
		require.Equal(t, "clear", emitted.Name.Name)
		require.NotNil(t, java.FindMarker[golang.Builtin](emitted.Name.Markers))
		require.NotNil(t, emitted.MethodType)
		require.Equal(t, "clear", emitted.MethodType.Name)
		require.Same(t, emitted.MethodType, emitted.Name.Type)
		require.Len(t, emitted.MethodType.ParameterTypes, 1)
		require.Same(t, originalCall.Arguments.Elements[0].Element.(*java.Identifier).Type, emitted.MethodType.ParameterTypes[0])
		parsed := caseyParse(t, "f.go", printer.Print(out))
		require.Equal(t, mapClearTypes(parsed), mapClearTypes(out))
		again, rows := caseyApply(t, out, map[string]string{"go.mod": "1.21"})
		require.Same(t, out, again)
		require.Empty(t, rows)
		outputs = append(outputs, out)
		signatures = append(signatures, mapClearTypes(out))
		for i, old := range outputs {
			require.Equal(t, signatures[i], mapClearTypes(old), "shared scaffold mutated")
		}
	}
}

func caseyNative(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/review\n\ngo 1.21\n"), 0600))
	for file, source := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, file), []byte(source), 0600))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	return strings.TrimSpace(string(out))
}
func TestCaseyMapClearNativeSiblingCounterexamples(t *testing.T) {
	for _, name := range []string{"clear", "delete"} {
		t.Run(name, func(t *testing.T) {
			signature := "func(m map[string]int)"
			if name == "delete" {
				signature = "func(m map[string]int,k string)"
			}
			sibling := `package main;var calls int;var (other, ` + name + ` = 1, ` + signature + `{calls++})`
			source := `package main;import "fmt";func main(){m:=map[string]int{"x":1};for k:=range m{delete(m,k)};fmt.Println(len(m),calls)}`
			cu := caseyParse(t, "main.go", source)
			s := caseyParse(t, "sibling.go", sibling)
			out, rows := caseyApply(t, cu, map[string]string{"go.mod": "1.21"}, s)
			require.False(t, rows[0].Eligible)
			require.Same(t, cu, out)
			before := caseyNative(t, map[string]string{"main.go": source, "sibling.go": sibling})
			after := caseyNative(t, map[string]string{"main.go": printer.Print(out), "sibling.go": sibling})
			forced := caseyNative(t, map[string]string{"main.go": strings.Replace(source, "for k:=range m{delete(m,k)}", "clear(m)", 1), "sibling.go": sibling})
			require.Equal(t, before, after)
			require.NotEqual(t, before, forced)
			t.Logf("held=%s; forced clear=%s", before, forced)
		})
	}
}

func TestCaseyMapClearNativeOutput(t *testing.T) {
	for _, c := range []struct {
		name, init string
		eligible   bool
		want       string
	}{
		{"string", `m:=map[string]int{"x":1}`, true, "0"},
		{"nil", `var m map[string]int`, true, "0"},
		{"pointer-int", `x:=1;m:=map[*int]int{&x:1}`, true, "0"},
		{"nan", `m:=map[float64]int{math.NaN():1}`, false, "1"},
		{"interface-nan", `m:=map[any]int{math.NaN():1}`, false, "1"},
		{"pointer-nan-conservative-hold", `x:=math.NaN();m:=map[*float64]int{&x:1}`, false, "0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			imports := `import "fmt"`
			if strings.Contains(c.init, "math.") {
				imports = `import("fmt";"math")`
			}
			source := `package main;` + imports + `;func main(){` + c.init + `;for k:=range m{delete(m,k)};fmt.Println(len(m))}`
			cu := caseyParse(t, "main.go", source)
			out, rows := caseyApply(t, cu, map[string]string{"go.mod": "1.21"})
			require.Equal(t, c.eligible, rows[0].Eligible, rows[0].Reason)
			if !c.eligible {
				require.Same(t, cu, out)
			}
			require.Equal(t, c.want, caseyNative(t, map[string]string{"main.go": source}))
			require.Equal(t, c.want, caseyNative(t, map[string]string{"main.go": printer.Print(out)}))
			if c.want == "1" {
				forced := strings.Replace(source, "for k:=range m{delete(m,k)}", "clear(m)", 1)
				require.Equal(t, "0", caseyNative(t, map[string]string{"main.go": forced}))
			}
		})
	}
}
