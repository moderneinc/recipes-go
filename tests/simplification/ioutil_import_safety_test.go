/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package simplification_test

import (
	"strings"
	"testing"

	"github.com/moderneinc/recipes-go/recipes/simplification"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
	"github.com/stretchr/testify/require"
)

func TestIoutilCallsAvoidSiblingPackageNames(t *testing.T) {
	for _, c := range []struct {
		name, target, imports, body string
		r                           recipe.Recipe
	}{
		{"ReadAll", "io", `"strings"`, `b,e:=ioutil.ReadAll(strings.NewReader("hello"));fmt.Println(string(b),e)`, &simplification.PreferIoReadAll{}},
		{"NopCloser", "io", `"strings"`, `r:=ioutil.NopCloser(strings.NewReader("hello"));fmt.Println(r.Close())`, &simplification.PreferIoNopCloser{}},
		{"ReadFile", "os", "", `b,e:=ioutil.ReadFile("missing");fmt.Println(len(b),e!=nil)`, &simplification.PreferOsReadFile{}},
		{"WriteFile", "os", "", `e:=ioutil.WriteFile("missing-parent/out",nil,0600);fmt.Println(e!=nil)`, &simplification.PreferOsWriteFile{}},
		{"CreateTemp", "os", "", `f,e:=ioutil.TempFile(".","file");if e!=nil{panic(e)};fmt.Println(f.Close())`, &simplification.PreferOsCreateTemp{}},
		{"MkdirTemp", "os", "", `d,e:=ioutil.TempDir(".","dir");fmt.Println(d!="",e)`, &simplification.PreferOsMkdirTemp{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			source := readDirSource(t, `package main;import("fmt";"io/ioutil";`+c.imports+`);func main(){`+c.body+`}`)
			files := map[string]string{"go.mod": "module example.com/test\n\ngo 1.16\n", "main.go": source, "sibling.go": readDirSource(t, "package main;var "+c.target+"=1")}
			before, err := independentNative(t, files)
			require.NoError(t, err, before)
			out := independentRewrite(t, c.r, files)
			after, err := independentNative(t, out)
			require.NoError(t, err, after)
			require.Equal(t, before, after)
			require.NotEqual(t, source, out["main.go"])
			require.Contains(t, out["main.go"], "rewrite"+c.target)
			require.Equal(t, out, independentRewrite(t, c.r, out))
		})
	}
}

func TestIoutilReadFileChoosesFreshQualifierForImportAndLocalNames(t *testing.T) {
	for _, c := range []struct{ name, imports, body string }{
		{"other-import", `os "bytes"`, `var buffer os.Buffer;_=buffer`},
		{"local-variable", "", `os:=1;_=os`},
		{"local-type", "", `type os struct{};_=os{}`},
		{"occupied-fallbacks", "", `os,rewriteos,rewriteos2:=1,2,3;_,_,_=os,rewriteos,rewriteos2`},
	} {
		t.Run(c.name, func(t *testing.T) {
			source := readDirSource(t, `package main;import("fmt";old "io/ioutil";`+c.imports+`);func main(){`+c.body+`;b,e:=old.ReadFile("missing");fmt.Println(len(b),e!=nil)}`)
			files := map[string]string{"go.mod": "module example.com/test\n\ngo 1.16\n", "main.go": source}
			before, err := independentNative(t, files)
			require.NoError(t, err, before)
			out := independentRewrite(t, &simplification.PreferOsReadFile{}, files)
			after, err := independentNative(t, out)
			require.NoError(t, err, after)
			require.Equal(t, before, after)
			require.NotEqual(t, source, out["main.go"])
			require.False(t, strings.Contains(out["main.go"], "old.ReadFile"))
		})
	}
}

func TestIoutilReadFilePreservesCommentsAndAttribution(t *testing.T) {
	source := readDirSource(t, `package main
import old "io/ioutil"
func read() ([]byte, error) {
 os := "missing"
 return old /* selector */ .ReadFile(
  /* argument */ os, // trailing
 )
}`)
	cu, err := parser.NewGoParser().Parse("main.go", source)
	require.NoError(t, err)
	beforeTypes := readDirTypes(cu)
	after, _ := applyReadDir(t, &simplification.PreferOsReadFile{}, cu)
	printed := printer.Print(after)
	require.Contains(t, printed, `rewriteos "os"`)
	require.Contains(t, printed, "rewriteos. /* selector */ ReadFile(\n\t\t/* argument */ os, // trailing\n\t)")
	fresh, err := parser.NewGoParser().Parse("main.go", printed)
	require.NoError(t, err)
	require.Equal(t, readDirTypes(fresh), readDirTypes(after))
	require.Equal(t, beforeTypes, readDirTypes(cu))
	require.Equal(t, source, printer.Print(cu))
}

func TestIoutilReadFileRequiresAttributedPackageCall(t *testing.T) {
	source := readDirSource(t, `package main;import "io/ioutil";func read(){_,_=ioutil.ReadFile("missing")}`)
	for _, missing := range []string{"method", "selector"} {
		t.Run(missing, func(t *testing.T) {
			cu, err := parser.NewGoParser().Parse("main.go", source)
			require.NoError(t, err)
			visitor.Walk(cu, func(tree java.Tree) bool {
				if call, ok := tree.(*java.MethodInvocation); ok && call.Name.Name == "ReadFile" {
					if missing == "method" {
						call.MethodType = nil
					} else {
						call.Select.Element.(*java.Identifier).Type = nil
					}
				}
				return true
			})
			after, _ := applyReadDir(t, &simplification.PreferOsReadFile{}, cu)
			require.Equal(t, source, printer.Print(after))
		})
	}
}

func TestIoutilReadFileExistingAlias(t *testing.T) {
	for _, c := range []struct {
		name, body string
		change     bool
	}{
		{"reuse", `_,_=fs.Stat("missing");_,_=old.ReadFile("missing")`, true},
		{"shadowed", `_,_=fs.Stat("missing");{fs:=1;_=fs;_,_=old.ReadFile("missing")}`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			source := readDirSource(t, `package main;import(fs "os";old "io/ioutil");func main(){`+c.body+`}`)
			files := map[string]string{"go.mod": "module example.com/test\n\ngo 1.16\n", "main.go": source}
			before, err := independentNative(t, files)
			require.NoError(t, err, before)
			out := independentRewrite(t, &simplification.PreferOsReadFile{}, files)
			after, err := independentNative(t, out)
			require.NoError(t, err, after)
			require.Equal(t, before, after)
			if c.change {
				require.Contains(t, out["main.go"], `fs.ReadFile("missing")`)
			} else {
				require.Equal(t, source, out["main.go"])
			}
		})
	}
}

func TestIoutilCallsReuseAnImportAddedByAnEarlierRecipe(t *testing.T) {
	source := readDirSource(t, `package main
import "io/ioutil"
func copyFile(from, to string) error {
 data, err := ioutil.ReadFile(from)
 if err != nil { return err }
 return ioutil.WriteFile(to, data, 0600)
}`)
	cu, err := parser.NewGoParser().Parse("main.go", source)
	require.NoError(t, err)
	read, _ := applyReadDir(t, &simplification.PreferOsReadFile{}, cu)
	written, _ := applyReadDir(t, &simplification.PreferOsWriteFile{}, read)
	printed := printer.Print(written)
	require.Contains(t, printed, "os.ReadFile(from)")
	require.Contains(t, printed, "os.WriteFile(to, data, 0600)")
	require.NotContains(t, printed, `"io/ioutil"`)
	fresh, err := parser.NewGoParser().Parse("main.go", printed)
	require.NoError(t, err)
	require.Equal(t, readDirTypes(fresh), readDirTypes(written))
}
