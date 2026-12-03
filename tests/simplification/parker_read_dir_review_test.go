/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package simplification_test

import (
	"go/ast"
	"go/importer"
	goparser "go/parser"
	"go/token"
	"go/types"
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

// Independent review of PR124 at 9450fbea4af76f84b3ee711f9f654e66864ad964.
// The deliberately red sibling-declaration regression is the review blocker.
func parkerApply(t *testing.T, r recipe.ScanningRecipe, path, source string, modules map[string]string, siblings ...*golang.CompilationUnit) (*golang.CompilationUnit, *golang.CompilationUnit, []simplification.ReadDirMigrationRow) {
	t.Helper()
	cu, err := parser.NewGoParser().Parse(path, source)
	require.NoError(t, err)
	originalTypes := readDirTypes(cu)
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
	for _, sibling := range siblings {
		scanner.Visit(sibling, ctx)
	}
	scanner.Visit(cu, ctx)
	editor := r.EditorWithData(acc)
	next := editor.Visit(cu, ctx)
	next = visitor.DrainAfterVisits(editor, next, ctx)
	require.Equal(t, source, printer.Print(cu), "input source must remain unchanged")
	require.Equal(t, originalTypes, readDirTypes(cu), "shared input attribution must remain unchanged")
	var rows []simplification.ReadDirMigrationRow
	for _, raw := range store.GetRows(simplification.ReadDirMigrationTable.Descriptor().Name, "") {
		rows = append(rows, raw.(simplification.ReadDirMigrationRow))
	}
	return cu, next.(*golang.CompilationUnit), rows
}

var parkerModule = map[string]string{"go.mod": "module example.com/probe\n\ngo 1.16\n"}

func parkerTypecheck(t *testing.T, source string) {
	t.Helper()
	fs := token.NewFileSet()
	f, err := goparser.ParseFile(fs, "main.go", source, goparser.AllErrors)
	require.NoError(t, err)
	_, err = (&types.Config{Importer: importer.Default()}).Check("example.com/probe", fs, []*ast.File{f}, nil)
	require.NoError(t, err, "%s", source)
}

func TestParkerReadDirUses(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		eligible     bool
	}{
		{"nested capture", `package p;import "io/ioutil";func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};func(){func(){for _,entry:=range entries{_=entry.Name()}}()}();return nil}`, true},
		{"delayed capture", `package p;import "io/ioutil";func f(dir string)(func()string,error){entries,err:=ioutil.ReadDir(dir);if err!=nil{return nil,err};return func()string{return entries[0].Name()},nil}`, true},
		{"deferred name", `package p;import "io/ioutil";func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};for _,entry:=range entries{defer entry.Name()};return nil}`, true},
		{"closure metadata", `package p;import "io/ioutil";func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};func(){for _,entry:=range entries{_=entry.Mode()}}();return nil}`, false},
		{"closure entry alias", `package p;import "io/ioutil";func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};for _,entry:=range entries{func(){alias:=entry;_=alias.Name()}()};return nil}`, false},
		{"closure result alias", `package p;import "io/ioutil";func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};func(){alias:=entries;_=alias}();return nil}`, false},
		{"entry address", `package p;import "io/ioutil";func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};for _,entry:=range entries{_= &entry};return nil}`, false},
		{"entry equality", `package p;import "io/ioutil";func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};for _,entry:=range entries{_=entry==nil};return nil}`, false},
		{"append", `package p;import "io/ioutil";func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};entries=append(entries,nil);return nil}`, false},
		{"slice", `package p;import "io/ioutil";func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};_=entries[:];return nil}`, false},
		{"index write", `package p;import "io/ioutil";func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};entries[0]=nil;return nil}`, false},
		{"error-path closure", `package p;import "io/ioutil";func f(dir string)(int,error){entries,err:=ioutil.ReadDir(dir);if err!=nil{return func()int{return len(entries)}(),err};return len(entries),nil}`, false},
		{"guard init clears error", `package p;import "io/ioutil";func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err=nil;err!=nil{return err};_=len(entries);return nil}`, false},
		{"guard init shadows error", `package p;import "io/ioutil";func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err:=error(nil);err!=nil{return err};_=len(entries);return err}`, false},
		{"no result variable", `package p;import "io/ioutil";func f(dir string)error{_,err:=ioutil.ReadDir(dir);return err}`, false},
		{"no results", `package p;import "io/ioutil";func f(dir string){ioutil.ReadDir(dir)}`, false},
		{"blank error", `package p;import "io/ioutil";func f(dir string)int{entries,_:=ioutil.ReadDir(dir);return len(entries)}`, false},
		{"bare error return", `package p;import "io/ioutil";func f(dir string)(err error){entries,err:=ioutil.ReadDir(dir);if err!=nil{return};_=len(entries);return}`, true},
		{"reused error capture", `package p;import "io/ioutil";func f(dir string)(err error){defer func(){_=err}();entries,err:=ioutil.ReadDir(dir);if nil!=err{return err};_=len(entries);return nil}`, true},
		{"same type shadow", `package p;import("io/ioutil";"os");func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};for _,entry:=range entries{_=entry.Name();func(entry os.FileInfo){_=entry.Mode()}(nil)};return nil}`, true},
		{"nested result shadow", `package p;import("io/ioutil";"os");func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};func(entries []os.FileInfo){for _,entry:=range entries{_=entry.Mode()}}(nil);_=len(entries);return nil}`, true},
		{"alias collision", `package p;import "io/ioutil";func f(dir string)error{os,rewriteos:=1,2;_,_=os,rewriteos;entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};_=len(entries);return nil}`, true},
		{"blank os import", `package p;import("io/ioutil";_ "os");func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};_=len(entries);return nil}`, false},
		{"dot os import", `package p;import("io/ioutil";. "os");func f()error{entries,err:=ioutil.ReadDir(TempDir());if err!=nil{return err};_=len(entries);return nil}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := readDirSource(t, tc.source)
			parkerTypecheck(t, source)
			input, audit, rows := parkerApply(t, &simplification.AuditReadDirMigration{}, "main.go", source, parkerModule)
			require.Same(t, input, audit)
			require.Len(t, rows, 1)
			require.Equal(t, tc.eligible, rows[0].Eligible, "%+v", rows[0])
			before, after, _ := parkerApply(t, &simplification.PreferOsReadDir{}, "main.go", source, parkerModule)
			originalTypes := readDirTypes(before)
			printed := printer.Print(after)
			require.Equal(t, tc.eligible, source != printed)
			parkerTypecheck(t, printed)
			fresh, err := parser.NewGoParser().Parse("main.go", printed)
			require.NoError(t, err)
			require.Equal(t, readDirTypes(fresh), readDirTypes(after))
			require.Equal(t, source, printer.Print(before))
			require.Equal(t, originalTypes, readDirTypes(before))
			again, _ := applyReadDir(t, &simplification.PreferOsReadDir{}, after)
			require.Same(t, after, again)
			if !tc.eligible {
				require.Same(t, before, after)
			}
		})
	}
}

func parkerNative(t *testing.T, files map[string]string, args ...string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte(parkerModule["go.mod"]), 0600))
	for name, source := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(source), 0600))
	}
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off")
	output, err := cmd.CombinedOutput()
	return string(output), err
}

func TestParkerReadDirSiblingDeclaration(t *testing.T) {
	for _, declaration := range []string{"var os = 1", "func os() {}", "type os struct{}", "const os = 1"} {
		t.Run(declaration, func(t *testing.T) {
			source := readDirSource(t, `package p;import "io/ioutil";func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};_=len(entries);return nil}`)
			siblingSource := "package p\n" + declaration + "\n"
			sibling, err := parser.NewGoParser().Parse("sibling.go", siblingSource)
			require.NoError(t, err)
			output, err := parkerNative(t, map[string]string{"main.go": source, "sibling.go": siblingSource}, "test", "./...")
			require.NoError(t, err, "before: %s", output)
			_, _, rows := parkerApply(t, &simplification.AuditReadDirMigration{}, "main.go", source, parkerModule, sibling)
			t.Logf("audit: %+v", rows)
			_, after, _ := parkerApply(t, &simplification.PreferOsReadDir{}, "main.go", source, parkerModule, sibling)
			output, err = parkerNative(t, map[string]string{"main.go": printer.Print(after), "sibling.go": siblingSource}, "test", "./...")
			require.NoError(t, err, "after must compile: %s\n%s", output, printer.Print(after))
		})
	}
}

func TestParkerReadDirComments(t *testing.T) {
	source := `package p
import old "io/ioutil"
func f(dir string) error {
 entries,err := old /* qualifier */ . /* selector */ ReadDir( /* open */
  dir, // trailing comma
  // before close
 ) // call end
 if err != nil {return err}
 _ = len(entries)
 return nil
}
`
	parkerTypecheck(t, source)
	_, after, _ := parkerApply(t, &simplification.PreferOsReadDir{}, "main.go", source, parkerModule)
	printed := printer.Print(after)
	require.NotEqual(t, source, printed)
	for _, comment := range []string{"/* qualifier */", "/* selector */", "/* open */", "// trailing comma", "// before close", "// call end"} {
		require.Equal(t, 1, strings.Count(printed, comment), printed)
	}
	parkerTypecheck(t, printed)
}

func TestParkerReadDirModuleBoundaries(t *testing.T) {
	source := readDirSource(t, `package p;import "io/ioutil";func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};_=len(entries);return nil}`)
	for _, tc := range []struct {
		name, path string
		modules    map[string]string
		eligible   bool
		version    string
	}{
		{"nested upgrade", "new/main.go", map[string]string{"go.mod": "module p\ngo 1.15\n", "new/go.mod": "module q\ngo 1.16\n"}, true, "1.16"},
		{"nested missing directive", "new/main.go", map[string]string{"go.mod": "module p\ngo 1.25\n", "new/go.mod": "module q\n"}, false, ""},
		{"sibling prefix", "older/main.go", map[string]string{"go.mod": "module p\ngo 1.16\n", "old/go.mod": "module q\ngo 1.15\n"}, true, "1.16"},
		{"outside module", "else/main.go", map[string]string{"app/go.mod": "module p\ngo 1.16\n"}, false, ""},
		{"toolchain only", "main.go", map[string]string{"go.mod": "module p\ntoolchain go1.25.0\n"}, false, ""},
		{"unsupported major", "main.go", map[string]string{"go.mod": "module p\ngo 2.0\n"}, false, "2.0"},
		{"patch version", "main.go", map[string]string{"go.mod": "module p\ngo 1.16.1\n"}, true, "1.16.1"},
		{"windows vendor", `vendor\example.com\p\main.go`, parkerModule, false, "1.16"},
		{"vendor similarly named", "vendorish/main.go", parkerModule, true, "1.16"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before, audit, rows := parkerApply(t, &simplification.AuditReadDirMigration{}, tc.path, source, tc.modules)
			require.Same(t, before, audit)
			require.Len(t, rows, 1)
			require.Equal(t, tc.version, rows[0].ModuleGoVersion)
			require.Equal(t, tc.eligible, rows[0].Eligible, "%+v", rows[0])
			before, after, _ := parkerApply(t, &simplification.PreferOsReadDir{}, tc.path, source, tc.modules)
			require.Equal(t, tc.eligible, printer.Print(after) != source)
			if !tc.eligible {
				require.Same(t, before, after)
			}
		})
	}
}

func TestParkerReadDirMixedCalls(t *testing.T) {
	source := readDirSource(t, `package p;import old "io/ioutil";func safe(dir string)error{entries,err:=old.ReadDir(dir);if err!=nil{return err};_=entries[0].Name();return nil};func metadata(dir string)error{entries,err:=old.ReadDir(dir);if err!=nil{return err};_=entries[0].Mode();return nil}`)
	_, _, rows := parkerApply(t, &simplification.AuditReadDirMigration{}, "main.go", source, parkerModule)
	require.Len(t, rows, 2)
	require.True(t, rows[0].Eligible)
	require.False(t, rows[1].Eligible)
	_, after, _ := parkerApply(t, &simplification.PreferOsReadDir{}, "main.go", source, parkerModule)
	printed := printer.Print(after)
	require.Equal(t, 1, strings.Count(printed, "old.ReadDir"))
	require.Equal(t, 1, strings.Count(printed, "os.ReadDir"))
	require.Contains(t, printed, `old "io/ioutil"`)
	parkerTypecheck(t, printed)
	fresh, err := parser.NewGoParser().Parse("main.go", printed)
	require.NoError(t, err)
	require.Equal(t, readDirTypes(fresh), readDirTypes(after))
}

func TestParkerReadDirNativeFilesystem(t *testing.T) {
	source := readDirSource(t, `package main;import("fmt";"io/ioutil";"os");var evaluations int;func path()string{evaluations++;return os.Args[1]};func scan()error{entries,err:=ioutil.ReadDir(path());if err!=nil{return err};fmt.Printf("count=%d;",len(entries));for _,entry:=range entries{func(){func(){fmt.Printf("%s=%t;",entry.Name(),entry.IsDir())}()}()};return nil};func main(){err:=scan();fmt.Printf("err=%v;evals=%d\n",err,evaluations)}`)
	_, after, _ := parkerApply(t, &simplification.PreferOsReadDir{}, "main.go", source, parkerModule)
	printed := printer.Print(after)
	require.NotEqual(t, source, printed)
	for _, name := range []string{"sorted names and symlinks", "empty", "missing", "not a directory", "metadata permission error"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			target := filepath.Join(root, "data")
			require.NoError(t, os.Mkdir(target, 0700))
			switch name {
			case "sorted names and symlinks":
				require.NoError(t, os.WriteFile(filepath.Join(target, "z"), []byte("z"), 0600))
				require.NoError(t, os.Mkdir(filepath.Join(target, "a"), 0700))
				require.NoError(t, os.Symlink("a", filepath.Join(target, "dir-link")))
				require.NoError(t, os.Symlink("missing", filepath.Join(target, "broken-link")))
			case "missing":
				target = filepath.Join(root, "missing")
			case "not a directory":
				target = filepath.Join(root, "file")
				require.NoError(t, os.WriteFile(target, nil, 0600))
			case "metadata permission error":
				if os.Geteuid() == 0 {
					t.Skip("root bypasses directory search permissions")
				}
				require.NoError(t, os.WriteFile(filepath.Join(target, "file"), nil, 0600))
				require.NoError(t, os.Chmod(target, 0400))
				t.Cleanup(func() { _ = os.Chmod(target, 0700) })
			}
			beforeOutput, err := parkerNative(t, map[string]string{"main.go": source}, "run", ".", target)
			require.NoError(t, err, beforeOutput)
			afterOutput, err := parkerNative(t, map[string]string{"main.go": printed}, "run", ".", target)
			require.NoError(t, err, afterOutput)
			t.Logf("before=%s after=%s", beforeOutput, afterOutput)
			if name == "metadata permission error" {
				// Documented API limitation, not another source-level blocker.
				require.Contains(t, beforeOutput, "permission denied")
				require.Contains(t, afterOutput, "err=<nil>")
				require.NotEqual(t, beforeOutput, afterOutput)
			} else if name == "not a directory" {
				// Stable-filesystem error detail differs too, independently of
				// deferred entry metadata: ioutil opens then reads; os opens a directory.
				require.Contains(t, beforeOutput, "err=readdirent ")
				require.Contains(t, afterOutput, "err=open ")
				require.Contains(t, beforeOutput, "not a directory")
				require.Contains(t, afterOutput, "not a directory")
			} else {
				require.Equal(t, beforeOutput, afterOutput)
			}
			require.Contains(t, afterOutput, "evals=1")
		})
	}
}
