/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package simplification_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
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

// Independent challenges of production head 50decbfc5f7e4470d3463b3d8d5d8ca10ad6e3ce.
// Native compilation uses a temporary module, never the repository workspace.
func parkerFinalNative(t *testing.T, sources map[string]string, args ...string) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/finalprobe\n\ngo 1.25.0\n"), 0600))
	for name, source := range sources {
		target := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(target), 0700))
		require.NoError(t, os.WriteFile(target, []byte(source), 0600))
	}
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOTOOLCHAIN=go1.25.0")
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
	return string(output)
}

// Run both recipes on the same loaded trees, checking attribution before and
// after each pass. Scan order is deliberately independent of edit order.
func parkerFinalPackage(t *testing.T, sources map[string]string, reverse bool, eligible bool) map[string]string {
	t.Helper()
	names := make([]string, 0, len(sources))
	trees := map[string]*golang.CompilationUnit{}
	originalTypes := map[string][]string{}
	for name, source := range sources {
		cu, err := parser.NewGoParser().Parse(name, source)
		require.NoError(t, err)
		require.Equal(t, source, printer.Print(cu))
		names = append(names, name)
		trees[name] = cu
		originalTypes[name] = readDirTypes(cu)
	}
	sort.Strings(names)
	if reverse {
		sort.Sort(sort.Reverse(sort.StringSlice(names)))
	}
	outputs := map[string]string{}
	for _, r := range []recipe.ScanningRecipe{&simplification.AuditReadDirMigration{}, &simplification.PreferOsReadDir{}} {
		ctx := recipe.NewExecutionContext()
		store := recipe.NewInMemoryDataTableStore()
		ctx.PutMessage(recipe.DataTableStoreKey, store)
		acc := r.InitialValue(ctx)
		scanner := r.Scanner(acc)
		gm, err := parser.ParseGoModFile("go.mod", "module example.com/finalprobe\n\ngo 1.25.0\n")
		require.NoError(t, err)
		require.Same(t, gm, scanner.Visit(gm, ctx))
		for _, name := range names {
			require.Same(t, trees[name], scanner.Visit(trees[name], ctx))
		}
		for _, name := range names {
			cu := trees[name]
			v := r.EditorWithData(acc)
			after := v.Visit(cu, ctx)
			after = visitor.DrainAfterVisits(v, after, ctx)
			printed := printer.Print(after)
			require.Equal(t, sources[name], printer.Print(cu))
			require.Equal(t, originalTypes[name], readDirTypes(cu))
			if _, audit := r.(*simplification.AuditReadDirMigration); audit {
				require.Same(t, cu, after)
			} else {
				outputs[name] = printed
				if printed == sources[name] {
					require.Same(t, cu, after)
				}
				fresh, err := parser.NewGoParser().Parse(name, printed)
				require.NoError(t, err)
				require.Equal(t, readDirTypes(fresh), readDirTypes(after.(*golang.CompilationUnit)))
			}
		}
		if _, audit := r.(*simplification.AuditReadDirMigration); audit {
			rows := store.GetRows(simplification.ReadDirMigrationTable.Descriptor().Name, "")
			require.Len(t, rows, 1)
			row := rows[0].(simplification.ReadDirMigrationRow)
			require.True(t, row.ResolvedCallee)
			require.Equal(t, "1.25.0", row.ModuleGoVersion)
			require.Equal(t, eligible, row.Eligible, "%+v", row)
			if !eligible {
				require.Contains(t, row.HoldReason, "shadowed")
			}
		}
	}
	return outputs
}

func TestParkerFinalExistingAliasShadows(t *testing.T) {
	for _, alias := range []string{"os", "disk", "rewriteos", "δ"} {
		for _, shape := range []string{"defined", "alias", "grouped alias", "generic function", "value receiver", "pointer receiver", "second receiver parameter", "unshadowed control"} {
			t.Run(alias+"/"+shape, func(t *testing.T) {
				decl, prefix, invoke := "", "func scan(dir string)", "scan(dir)"
				body := ""
				eligible := false
				switch shape {
				case "defined":
					body = "type " + alias + " int;"
				case "alias":
					body = "type " + alias + " = int;"
				case "grouped alias":
					body = "type (unused int; " + alias + " = []unused);"
				case "generic function":
					prefix, invoke = "func scan["+alias+" ~int](dir string)", "scan[int](dir)"
				case "value receiver":
					decl = "type Box[T any] struct{};"
					prefix, invoke = "func (b Box["+alias+"]) scan(dir string)", "(Box[int]{}).scan(dir)"
				case "pointer receiver":
					decl = "type Box[T any] struct{};"
					prefix, invoke = "func (b *Box["+alias+"]) scan(dir string)", "(&Box[int]{}).scan(dir)"
				case "second receiver parameter":
					decl = "type Box[A, B any] struct{};"
					prefix, invoke = "func (b *Box[_, "+alias+"]) scan(dir string)", "(&Box[string,int]{}).scan(dir)"
				case "unshadowed control":
					eligible = true
				}
				source := readDirSource(t, fmt.Sprintf(`package main; import("fmt";"io/ioutil";%s "os");%s %s(string,error){%s entries,err:=ioutil.ReadDir(dir);if err!=nil{return "",err};out:="";for _,entry:=range entries {out+=fmt.Sprintf("%%s:%%t;",entry.Name(),entry.IsDir())};return out,nil};func main(){dir:=%s.Args[1];out,err:=%s;fmt.Printf("%%s|%%v",out,err)}`, alias, decl, prefix, body, alias, invoke))
				inputs := map[string]string{"main.go": source}
				parkerFinalNative(t, inputs, "test", "./...")
				outputs := parkerFinalPackage(t, inputs, false, eligible)
				require.Equal(t, eligible, source != outputs["main.go"])
				parkerFinalNative(t, outputs, "test", "./...")
				root := t.TempDir()
				require.NoError(t, os.WriteFile(filepath.Join(root, "z"), nil, 0600))
				require.NoError(t, os.Mkdir(filepath.Join(root, "a"), 0700))
				before := parkerFinalNative(t, inputs, "run", ".", root)
				after := parkerFinalNative(t, outputs, "run", ".", root)
				require.Equal(t, "a:true;z:false;|<nil>", before)
				require.Equal(t, before, after)
			})
		}
	}
}

func TestParkerFinalFallbackNames(t *testing.T) {
	source := readDirSource(t, `package p;import "io/ioutil";func scan(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};for _,entry:=range entries{_=entry.Name()};return nil}`)
	for _, tc := range []struct {
		name, path, sibling, qualifier string
	}{
		{"mixed declarations", "sibling.go", `package p;var os,rewriteos=1,2;const(rewriteos2=1;rewriteos3);type(rewriteos4 int;rewriteos5 = int);func rewriteos6[T any](){};type rewriteos7[T any] struct{};type rewriteos8[T any] = []T`, "rewriteos9"},
		{"same-package tests", "sibling_test.go", `package p;type os[T any] = []T;var rewriteos,rewriteos2 int;func rewriteos3(){}`, "rewriteos4"},
		{"unrelated package", "sibling_test.go", `package p_test;type os[T any] = []T;var rewriteos,rewriteos2 int`, "os"},
		{"unrelated directory", "nested/sibling.go", `package p;type os[T any] = []T;var rewriteos,rewriteos2 int`, "os"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inputs := map[string]string{"read.go": source, tc.path: readDirSource(t, tc.sibling)}
			parkerFinalNative(t, inputs, "test", "./...")
			var first map[string]string
			for _, reverse := range []bool{false, true} {
				outputs := parkerFinalPackage(t, inputs, reverse, true)
				require.Contains(t, outputs["read.go"], tc.qualifier+".ReadDir(dir)")
				require.Equal(t, inputs[tc.path], outputs[tc.path])
				parkerFinalNative(t, outputs, "test", "./...")
				if first != nil {
					require.Equal(t, first, outputs)
				}
				first = outputs
				require.Equal(t, outputs, readDirRewritePackage(t, outputs, !reverse))
			}
		})
	}
}

func TestParkerFinalVersionGateWithSibling(t *testing.T) {
	source := readDirSource(t, `package p;import "io/ioutil";func scan(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};_=len(entries);return nil}`)
	sibling, err := parser.NewGoParser().Parse("sibling.go", "package p;type os = int")
	require.NoError(t, err)
	for _, version := range []string{"1.15", "1.16", "1.25.0"} {
		t.Run(version, func(t *testing.T) {
			modules := map[string]string{"go.mod": "module p\ngo " + version + "\n"}
			before, audit, rows := parkerApply(t, &simplification.AuditReadDirMigration{}, "read.go", source, modules, sibling)
			require.Same(t, before, audit)
			require.Len(t, rows, 1)
			require.Equal(t, version != "1.15", rows[0].Eligible)
			before, after, _ := parkerApply(t, &simplification.PreferOsReadDir{}, "read.go", source, modules, sibling)
			if version == "1.15" {
				require.Same(t, before, after)
			} else {
				require.Contains(t, printer.Print(after), "rewriteos.ReadDir")
			}
			require.Equal(t, version != "1.15", strings.Contains(printer.Print(after), "rewriteos.ReadDir"))
		})
	}
}
