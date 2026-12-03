/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package simplification_test

import (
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
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
	"github.com/stretchr/testify/require"
)

func independentRewrite(t *testing.T, r recipe.Recipe, files map[string]string) map[string]string {
	t.Helper()
	var paths []string
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	var trees []java.Tree
	for _, p := range paths {
		if filepath.Base(strings.ReplaceAll(p, "\\", "/")) == "go.mod" {
			gm, e := parser.ParseGoModFile(p, files[p])
			require.NoError(t, e)
			trees = append(trees, gm)
		} else {
			cu, e := parser.NewGoParser().Parse(p, files[p])
			require.NoError(t, e)
			trees = append(trees, cu)
		}
	}
	ctx := recipe.NewExecutionContext()
	var apply func(recipe.Recipe)
	apply = func(r recipe.Recipe) {
		ed := r.Editor()
		if sr, ok := r.(recipe.ScanningRecipe); ok {
			a := sr.InitialValue(ctx)
			sc := sr.Scanner(a)
			for _, tr := range trees {
				sc.Visit(tr, ctx)
			}
			ed = sr.EditorWithData(a)
		}
		if ed != nil {
			for i, tr := range trees {
				next := ed.Visit(tr, ctx)
				trees[i] = visitor.DrainAfterVisits(ed, next, ctx)
			}
		}
		for _, child := range r.RecipeList() {
			apply(child)
		}
	}
	apply(r)
	out := map[string]string{}
	for i, p := range paths {
		out[p] = printer.Print(trees[i])
	}
	return out
}

func independentNative(t *testing.T, files map[string]string) (string, error) {
	return independentNativeGo(t, files, "go")
}

func independentNativeGo(t *testing.T, files map[string]string, binary string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	for p, s := range files {
		dst := filepath.Join(dir, p)
		require.NoError(t, os.MkdirAll(filepath.Dir(dst), 0755))
		require.NoError(t, os.WriteFile(dst, []byte(s), 0644))
	}
	cmd := exec.Command(binary, "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off")
	b, e := cmd.CombinedOutput()
	return string(b), e
}

func TestIndependentDiscardNative(t *testing.T) {
	for _, c := range []struct {
		name, source, sibling string
		change                bool
	}{
		{"ordinary", `package main;import("fmt";"io/ioutil");func main(){n,e:=ioutil.Discard.Write([]byte("abc"));fmt.Println(n,e)}`, "", true},
		{"aliased", `package main;import("fmt";old "io/ioutil");func main(){n,e:=old.Discard.Write([]byte("abc"));fmt.Println(n,e)}`, "", true},
		{"fresh-name", `package main;import("fmt";"io/ioutil");func main(){io:=1;n,e:=ioutil.Discard.Write([]byte("abc"));fmt.Println(io,n,e)}`, "", true},
		{"sibling-name", `package main;import("fmt";old "io/ioutil");func main(){n,e:=old.Discard.Write([]byte("abc"));fmt.Println(n,e)}`, `package main;var io=1`, true},
		{"modern-write", `package main;import("bytes";"fmt";"io";"io/ioutil");func main(){var b bytes.Buffer;io.Discard=&b;ioutil.Discard.Write([]byte("abc"));fmt.Println(b.String())}`, "", false},
		{"legacy-write", `package main;import("bytes";"fmt";"io";"io/ioutil");func main(){var b bytes.Buffer;ioutil.Discard=&b;io.Discard.Write([]byte("abc"));fmt.Println(b.String())}`, "", false},
		{"address-alias", `package main;import("bytes";"fmt";out "io";old "io/ioutil");func main(){var b bytes.Buffer;p:=&out.Discard;*p=&b;old.Discard.Write([]byte("abc"));fmt.Println(b.String())}`, "", false},
		{"address-equality", `package main;import("fmt";"io";"io/ioutil");func main(){fmt.Println(&io.Discard==&ioutil.Discard)}`, "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			files := map[string]string{"go.mod": "module example.com/review\n\ngo 1.16\n", "main.go": readDirSource(t, c.source)}
			if c.sibling != "" {
				files["sibling.go"] = readDirSource(t, c.sibling)
			}
			before, e := independentNative(t, files)
			require.NoError(t, e, before)
			out := independentRewrite(t, &simplification.PreferIoDiscard{}, files)
			after, e := independentNative(t, out)
			require.NoError(t, e, after)
			require.Equal(t, before, after)
			if c.change {
				require.NotEqual(t, files["main.go"], out["main.go"])
			} else {
				require.Equal(t, files["main.go"], out["main.go"])
			}
		})
	}
}

func TestIndependentDiscardExistingQualifierTypeShadow(t *testing.T) {
	for _, c := range []struct{ name, body string }{
		{"type", `type io struct{};_=io{}`},
		{"grouped-alias", `type(io=int);_=io(1)`},
	} {
		t.Run(c.name, func(t *testing.T) {
			files := map[string]string{"go.mod": "module example.com/review\n\ngo 1.16\n", "main.go": readDirSource(t, `package main;import("fmt";"io";"io/ioutil");var w io.Writer;func main(){`+c.body+`;n,e:=ioutil.Discard.Write([]byte("abc"));fmt.Println(n,e)}`)}
			before, e := independentNative(t, files)
			require.NoError(t, e, before)
			out := independentRewrite(t, &simplification.PreferIoDiscard{}, files)
			after, e := independentNative(t, out)
			require.NoError(t, e, after)
			require.Equal(t, before, after)
		})
	}
}

func TestIndependentIoutilModulePaths(t *testing.T) {
	for _, c := range []struct {
		name, root, nested, source, version string
		change                              bool
	}{
		{"normal-old", "go.mod", "legacy/go.mod", "legacy/main.go", "1.15", false},
		{"dot-prefix-old", "./go.mod", "./legacy/go.mod", "./legacy/main.go", "1.15", false},
		{"dot-prefix-unknown", "./go.mod", "./legacy/go.mod", "./legacy/main.go", "", false},
		{"windows-old", "root\\go.mod", "root\\legacy\\go.mod", "root\\legacy\\main.go", "1.15", false},
		{"prefix-boundary", "root/go.mod", "root/legacy/go.mod", "root/legacy2/main.go", "1.15", true},
		{"nested-new", "go.mod", "nested/go.mod", "nested/main.go", "1.16.0", true},
	} {
		for _, api := range ioutilCases() {
			t.Run(c.name+"/"+api.name, func(t *testing.T) {
				src := readDirSource(t, api.source)
				gm := "module example.com/nested\n"
				if c.version != "" {
					gm += "\ngo " + c.version + "\n"
				}
				files := map[string]string{c.root: "module example.com/root\n\ngo 1.25\n", c.nested: gm, c.source: src}
				out := independentRewrite(t, api.recipe, files)
				if c.change {
					require.NotEqual(t, src, out[c.source])
				} else {
					require.Equal(t, src, out[c.source])
				}
			})
		}
	}
}

func TestIndependentIoutilNativeVersionControls(t *testing.T) {
	legacy := os.Getenv("INDEPENDENT_GO115_BIN")
	if legacy == "" {
		t.Skip("set INDEPENDENT_GO115_BIN to a verified Go 1.15 executable")
	}
	source := readDirSource(t, `package main;import("fmt";"io/ioutil";"os";"strings");func main(){d,e:=ioutil.TempDir("","review");if e!=nil{panic(e)};defer os.RemoveAll(d);f,e:=ioutil.TempFile(d,"file");if e!=nil{panic(e)};f.Close();if e=ioutil.WriteFile(f.Name(),[]byte("abc"),0600);e!=nil{panic(e)};b,e:=ioutil.ReadFile(f.Name());if e!=nil{panic(e)};r:=ioutil.NopCloser(strings.NewReader(string(b)));defer r.Close();b,e=ioutil.ReadAll(r);if e!=nil{panic(e)};n,e:=ioutil.Discard.Write(b);fmt.Println(string(b),n,e)}`)
	recipes := []recipe.Recipe{&simplification.PreferIoReadAll{}, &simplification.PreferIoNopCloser{}, &simplification.PreferIoDiscard{}, &simplification.PreferOsReadFile{}, &simplification.PreferOsWriteFile{}, &simplification.PreferOsCreateTemp{}, &simplification.PreferOsMkdirTemp{}}
	for _, version := range []string{"1.15", "1.16"} {
		t.Run(version, func(t *testing.T) {
			files := map[string]string{"go.mod": "module example.com/review\n\ngo " + version + "\n", "main.go": source}
			expected, e := independentNativeGo(t, files, legacy)
			require.NoError(t, e, expected)
			out := files
			for _, r := range recipes {
				out = independentRewrite(t, r, out)
			}
			if version == "1.15" {
				require.Equal(t, source, out["main.go"])
				actual, e := independentNativeGo(t, out, legacy)
				require.NoError(t, e, actual)
				require.Equal(t, expected, actual)
			} else {
				require.NotEqual(t, source, out["main.go"])
				require.NotContains(t, out["main.go"], "ioutil.")
				actual, e := independentNative(t, out)
				require.NoError(t, e, actual)
				require.Equal(t, expected, actual)
				failure, e := independentNativeGo(t, out, legacy)
				require.Error(t, e, failure)
				for _, api := range []string{"ReadAll", "NopCloser", "Discard", "ReadFile", "WriteFile", "CreateTemp", "MkdirTemp"} {
					require.Contains(t, failure, api)
				}
			}
		})
	}
}

func TestIndependentIoutilDotPathNativeCompatibility(t *testing.T) {
	legacy := os.Getenv("INDEPENDENT_GO115_BIN")
	if legacy == "" {
		t.Skip("set INDEPENDENT_GO115_BIN to a verified Go 1.15 executable")
	}
	source := readDirSource(t, `package main;import("fmt";"io/ioutil");func main(){_,e:=ioutil.ReadFile("missing");fmt.Println(e!=nil)}`)
	files := map[string]string{"./go.mod": "module example.com/root\n\ngo 1.25\n", "./legacy/go.mod": "module example.com/legacy\n\ngo 1.15\n", "./legacy/main.go": source}
	original := map[string]string{"go.mod": files["./legacy/go.mod"], "main.go": source}
	before, e := independentNativeGo(t, original, legacy)
	require.NoError(t, e, before)
	out := independentRewrite(t, &simplification.PreferOsReadFile{}, files)
	migrated := map[string]string{"go.mod": out["./legacy/go.mod"], "main.go": out["./legacy/main.go"]}
	after, e := independentNativeGo(t, migrated, legacy)
	require.NoError(t, e, after)
	require.Equal(t, before, after)
}
