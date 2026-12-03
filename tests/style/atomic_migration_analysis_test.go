/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package style_test

import (
	"fmt"
	"go/ast"
	"go/importer"
	goparser "go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"

	"github.com/moderneinc/recipes-go/diagnostic"
	"github.com/moderneinc/recipes-go/recipes/style"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
	"github.com/stretchr/testify/require"
)

func atomicRun(t *testing.T, cu *golang.CompilationUnit, modules map[string]string) (*golang.CompilationUnit, []style.AtomicMigrationRow) {
	t.Helper()
	r := &style.FindDeprecatedAtomicFunctions{}
	ctx := recipe.NewExecutionContext()
	store := recipe.NewInMemoryDataTableStore()
	ctx.PutMessage(recipe.DataTableStoreKey, store)
	acc := r.InitialValue(ctx)
	scanner := r.Scanner(acc)
	for path, source := range modules {
		gm, err := parser.ParseGoModFile(path, source)
		require.NoError(t, err)
		scanner.Visit(gm, ctx)
	}
	out := r.EditorWithData(acc).Visit(cu, ctx).(*golang.CompilationUnit)
	var rows []style.AtomicMigrationRow
	for _, row := range store.GetRows(style.AtomicMigrationTable.Descriptor().Name, "") {
		rows = append(rows, row.(style.AtomicMigrationRow))
	}
	return out, rows
}

// The Go compiler is an independent oracle for the actual function owners.
func nativeAtomicCalls(t *testing.T, source string) int {
	t.Helper()
	fs := token.NewFileSet()
	f, err := goparser.ParseFile(fs, "main.go", source, 0)
	require.NoError(t, err)
	info := &types.Info{Uses: map[*ast.Ident]types.Object{}}
	conf := types.Config{Importer: importer.Default()}
	_, err = conf.Check("example.org/p", fs, []*ast.File{f}, info)
	require.NoError(t, err)
	count := 0
	ast.Inspect(f, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		var id *ast.Ident
		switch f := c.Fun.(type) {
		case *ast.Ident:
			id = f
		case *ast.SelectorExpr:
			id = f.Sel
		}
		if id != nil {
			if fn, ok := info.Uses[id].(*types.Func); ok && fn.Pkg() != nil && fn.Pkg().Path() == "sync/atomic" && fn.Type().(*types.Signature).Recv() == nil {
				count++
			}
		}
		return true
	})
	return count
}

func TestAtomicMigrationNativeOwnerAndShape(t *testing.T) {
	cases := []struct {
		name, source string
		shapes       []string
	}{
		{"alias and address shapes", `package p
import a "sync/atomic"
import "unsafe"
type state struct { value int64 }
func f(p *int64,s *state,xs []int64,ptr *unsafe.Pointer){
 var local int64
 a.AddInt64(&local,1)
 a.LoadInt64(p)
 a.StoreInt64(&s.value,2)
 a.SwapInt64(&xs[0],3)
 a.CompareAndSwapPointer(ptr,nil,nil)
 a.AndInt64(&local,7)
 a.OrInt64(&local,8)
}`, []string{"address of identifier", "pointer identifier", "address of field", "address of indexed element", "pointer identifier", "address of identifier", "address of identifier"}},
		{"dot import", `package p
import . "sync/atomic"
func f(){var x uint32;LoadUint32(&x)}`, []string{"address of identifier"}},
		{"shadowed package", `package p
import "sync/atomic"
type other struct{}
func(other) LoadInt32(*int32)int32{return 0}
func f(){var x int32;atomic.LoadInt32(&x);{atomic:=other{};atomic.LoadInt32(&x)}}`, []string{"address of identifier"}},
		{"function field", `package p
func f(){atomic:=struct{AddInt32 func(*int32,int32)int32}{func(*int32,int32)int32{return 0}};var x int32;atomic.AddInt32(&x,1)}`, nil},
		{"typed method", `package p
import "sync/atomic"
func f(){var atomic atomic.Int64;atomic.Add(1)}`, nil},
		{"pointer alias", `package p
import a "sync/atomic"
type number = int64
func f(p *number){a.LoadInt64(p)}`, []string{"pointer identifier"}},
		{"converted named pointer", `package p
import a "sync/atomic"
type number int64
func f(p *number){a.LoadInt64((*int64)(p))}`, []string{"pointer expression"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expected := nativeAtomicCalls(t, tc.source)
			cu, err := parser.NewGoParser().Parse("main.go", tc.source)
			require.NoError(t, err)
			out, rows := atomicRun(t, cu, map[string]string{"go.mod": "module example.org/p\ngo 1.23\n"})
			require.Len(t, rows, expected)
			require.Len(t, rows, len(tc.shapes))
			require.Equal(t, tc.source, printer.Print(cu), "input tree unchanged")
			require.Equal(t, tc.source, printer.Print(out), "declarations and source unchanged apart from markers")
			for i, row := range rows {
				require.Equal(t, "sync/atomic", row.FunctionOwner)
				require.Equal(t, tc.shapes[i], row.AddressShape)
				require.NotEqual(t, "unknown", row.AddressType)
				require.Equal(t, "1.23", row.ModuleGoVersion)
				require.Contains(t, row.Limits, "no conversion safety proven")
				if strings.HasPrefix(row.Function, "And") || strings.HasPrefix(row.Function, "Or") {
					require.Equal(t, "1.23", row.RequiredGoVersion)
				} else {
					require.Equal(t, "1.19", row.RequiredGoVersion)
				}
			}
			again, rowsAgain := atomicRun(t, out, map[string]string{"go.mod": "module example.org/p\ngo 1.23\n"})
			require.Equal(t, rows, rowsAgain)
			require.Equal(t, printer.Print(out), printer.Print(again))
		})
	}
}

func TestAtomicMigrationVersionEvidence(t *testing.T) {
	for _, tc := range []struct{ name, version, status string }{
		{"old", "1.18", "below"}, {"minimum", "1.19", "supports"}, {"patch", "1.19.2", "supports"}, {"missing", "", "unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cu, err := parser.NewGoParser().Parse("nested/main.go", `package p;import "sync/atomic";func f(p *int32){atomic.LoadInt32(p)}`)
			require.NoError(t, err)
			nested := "module example.org/nested\n"
			if tc.version != "" {
				nested += "go " + tc.version + "\n"
			}
			_, rows := atomicRun(t, cu, map[string]string{"go.mod": "module example.org/root\ngo 1.25\n", "nested/go.mod": nested + "toolchain go1.25.0\n"})
			require.Len(t, rows, 1)
			require.Equal(t, tc.version, rows[0].ModuleGoVersion)
			require.Contains(t, rows[0].VersionStatus, tc.status)
		})
	}
}

type atomicEraseOwner struct{ visitor.GoVisitor }

func (v *atomicEraseOwner) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	mi = v.GoVisitor.VisitMethodInvocation(mi, p).(*java.MethodInvocation)
	copy := *mi
	copy.MethodType = nil
	return &copy
}
func TestAtomicMigrationMissingAttributionIsNotAnAtomicFinding(t *testing.T) {
	source := `package p;import "sync/atomic";func f(p *int32){atomic.LoadInt32(p)}`
	cu, err := parser.NewGoParser().Parse("main.go", source)
	require.NoError(t, err)
	damaged := visitor.Init(&atomicEraseOwner{}).Visit(cu, nil).(*golang.CompilationUnit)
	out, rows := atomicRun(t, damaged, nil)
	require.Same(t, damaged, out)
	require.Empty(t, rows)
	p := parser.NewGoParser()
	p.ParseOnly = true
	untyped, err := p.Parse("main.go", source)
	require.NoError(t, err)
	out, rows = atomicRun(t, untyped, nil)
	require.Same(t, untyped, out)
	require.Empty(t, rows)
}
func TestAtomicMigrationDoesNotClaimDeprecationOrDiagnosticFix(t *testing.T) {
	r := &style.FindDeprecatedAtomicFunctions{}
	require.NotContains(t, r.DisplayName(), "deprecated")
	if mappings, ok := any(r).(diagnostic.HasMappings); ok {
		require.Empty(t, mappings.DiagnosticMappings())
	}
}

func TestAtomicMigrationDoesNotAssignParentModuleToVendor(t *testing.T) {
	cu, err := parser.NewGoParser().Parse("vendor/example.org/lib/main.go", `package p;import "sync/atomic";func f(p *int32){atomic.LoadInt32(p)}`)
	require.NoError(t, err)
	_, rows := atomicRun(t, cu, map[string]string{"go.mod": "module example.org/root\ngo 1.25\n"})
	require.Len(t, rows, 1)
	require.Empty(t, rows[0].ModuleGoVersion)
	require.Contains(t, rows[0].VersionStatus, "vendor")
}

func TestAtomicMigrationAllFreeFunctions(t *testing.T) {
	source := "package p\nimport a \"sync/atomic\"\nimport \"unsafe\"\nfunc f(){\n"
	for _, suffix := range []string{"Int32", "Int64", "Uint32", "Uint64", "Uintptr", "Pointer"} {
		typ := strings.ToLower(suffix)
		if suffix == "Pointer" {
			typ = "unsafe.Pointer"
		}
		source += fmt.Sprintf("var x%s %s\n", suffix, typ)
		for _, method := range []string{"Add", "Load", "Store", "Swap", "CompareAndSwap", "And", "Or"} {
			if suffix == "Pointer" && (method == "Add" || method == "And" || method == "Or") {
				continue
			}
			args := "&x" + suffix
			value := "0"
			if suffix == "Pointer" {
				value = "nil"
			}
			if method != "Load" {
				args += "," + value
			}
			if method == "CompareAndSwap" {
				args += "," + value
			}
			source += fmt.Sprintf("a.%s%s(%s)\n", method, suffix, args)
		}
	}
	source += "}"
	require.Equal(t, 39, nativeAtomicCalls(t, source))
	cu, err := parser.NewGoParser().Parse("main.go", source)
	require.NoError(t, err)
	_, rows := atomicRun(t, cu, map[string]string{"go.mod": "module p\ngo 1.19\n"})
	require.Len(t, rows, 39)
	for _, row := range rows {
		require.True(t, strings.HasPrefix(row.ExpectedAddressType, "*"))
		if strings.HasPrefix(row.Function, "And") || strings.HasPrefix(row.Function, "Or") {
			require.Contains(t, row.VersionStatus, "below")
		}
	}
}

func TestAtomicMigrationNearestModuleOverridesRoot(t *testing.T) {
	for _, dir := range []string{"a", "nested", "a/b"} {
		for _, tc := range []struct{ name, root, nested, status string }{
			{"old", "1.25", "1.18", "below"},
			{"new", "1.18", "1.25", "supports"},
			{"missing", "1.25", "", "unavailable"},
		} {
			t.Run(dir+"/"+tc.name, func(t *testing.T) {
				cu, err := parser.NewGoParser().Parse(dir+"/main.go", `package p;import "sync/atomic";func f(p *int32){atomic.LoadInt32(p)}`)
				require.NoError(t, err)
				nested := "module example.org/nested\n"
				if tc.nested != "" {
					nested += "go " + tc.nested + "\n"
				}
				// Repeat the public scan/edit path to exercise randomized map iteration.
				// A one-letter directory must outrank the root '.', although both have length 1.
				for iteration := 0; iteration < 100; iteration++ {
					_, rows := atomicRun(t, cu, map[string]string{
						"go.mod":        "module example.org/root\ngo " + tc.root + "\n",
						dir + "/go.mod": nested + "toolchain go1.25.0\n",
					})
					require.Len(t, rows, 1)
					require.Equal(t, tc.nested, rows[0].ModuleGoVersion, "iteration %d", iteration)
					require.Contains(t, rows[0].VersionStatus, tc.status, "iteration %d", iteration)
				}
			})
		}
	}
}
