/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package simplification_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/moderneinc/recipes-go/recipes/simplification"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
	"github.com/stretchr/testify/require"
)

func importReviewRecipes() []recipe.ScanningRecipe {
	return []recipe.ScanningRecipe{&simplification.PreferIoReadAll{}, &simplification.PreferIoNopCloser{}, &simplification.PreferOsReadFile{}, &simplification.PreferOsWriteFile{}, &simplification.PreferOsCreateTemp{}, &simplification.PreferOsMkdirTemp{}}
}

func TestImportReviewSiblingKindsPathsAndOrders(t *testing.T) {
	for _, decl := range []string{
		`var io,os=1,2`, `const(io=1;os=2)`, `func io(){};func os(){}`,
		`type io struct{};type os struct{}`, `type(io=int;os=string)`,
		`var(io=1;os=2;rewriteio=3;rewriteos=4;rewriteio2=5;rewriteos2=6)`,
	} {
		t.Run(decl, func(t *testing.T) {
			source := readDirSource(t, `package main;import("fmt";old "io/ioutil";"strings");func main(){b,e:=old.ReadAll(old.NopCloser(strings.NewReader("abc")));fmt.Println(string(b),e);_,e=old.ReadFile("missing");fmt.Println(e!=nil);e=old.WriteFile("missing-parent/out",nil,0600);fmt.Println(e!=nil);_,e=old.TempFile("missing-parent","x");fmt.Println(e!=nil);_,e=old.TempDir("missing-parent","x");fmt.Println(e!=nil)}`)
			sibling := readDirSource(t, "package main;"+decl)
			native := map[string]string{"go.mod": "module example.com/review\n\ngo 1.16\n", "main.go": source, "sibling.go": sibling}
			before, e := independentNative(t, native)
			require.NoError(t, e, before)
			for _, paths := range [][2]string{{"./main.go", "sibling.go"}, {"pkg/../main.go", "./sibling.go"}, {".\\main.go", "sibling.go"}} {
				for _, reverse := range []bool{false, true} {
					read := discardUnit(t, paths[0], source)
					other := discardUnit(t, paths[1], sibling)
					next := read
					recipes := importReviewRecipes()
					if reverse {
						for i, j := 0, len(recipes)-1; i < j; i, j = i+1, j-1 {
							recipes[i], recipes[j] = recipes[j], recipes[i]
						}
					}
					for _, r := range recipes {
						order := []*golang.CompilationUnit{next, other}
						index := 0
						if reverse {
							order = []*golang.CompilationUnit{other, next}
							index = 1
						}
						out, _ := discardRun(t, r, order...)
						next = out[index].(*golang.CompilationUnit)
					}
					printed := printer.Print(next)
					require.NotContains(t, printed, "old.")
					require.Contains(t, printed, "rewriteio")
					require.Contains(t, printed, "rewriteos")
					fresh := discardUnit(t, paths[0], printed)
					require.Equal(t, readDirTypes(fresh), readDirTypes(next))
					require.Equal(t, source, printer.Print(read))
					for _, r := range recipes {
						out, _ := discardRun(t, r, next, other)
						require.Same(t, next, out[0])
					}
					native["main.go"] = printed
					after, e := independentNative(t, native)
					require.NoError(t, e, after)
					require.Equal(t, before, after)
				}
			}
		})
	}
}

func TestImportReviewSequentialDiscardSafety(t *testing.T) {
	for _, mutation := range []string{"", `old.Discard=nil`, `_= &old.Discard`} {
		for _, reverse := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%v", mutation, reverse), func(t *testing.T) {
				source := readDirSource(t, `package main;import(old "io/ioutil";"strings");func f(){io:=1;_=io;_,_=old.ReadAll(old.NopCloser(strings.NewReader("x")));_=old.Discard;`+mutation+`}`)
				cu := discardUnit(t, "main.go", source)
				recipes := []recipe.ScanningRecipe{&simplification.PreferIoReadAll{}, &simplification.PreferIoNopCloser{}, &simplification.PreferIoDiscard{}}
				if reverse {
					recipes[0], recipes[2] = recipes[2], recipes[0]
				}
				for _, r := range recipes {
					cu, _ = applyReadDir(t, r, cu)
				}
				printed := printer.Print(cu)
				require.Contains(t, printed, "rewriteio.ReadAll(rewriteio.NopCloser(")
				if mutation == "" {
					require.NotContains(t, printed, "old.")
					require.Contains(t, printed, "rewriteio.Discard")
				} else {
					require.Contains(t, printed, "old.Discard")
				}
				fresh := discardUnit(t, "main.go", printed)
				require.Equal(t, readDirTypes(fresh), readDirTypes(cu))
				for _, r := range recipes {
					again, _ := applyReadDir(t, r, cu)
					require.Same(t, cu, again)
				}
			})
		}
	}
}

func TestImportReviewAliasShadows(t *testing.T) {
	for _, decl := range []string{`var fs=1;_=fs`, `const fs=1;_=fs`, `type fs struct{};_=fs{}`, `type fs=int;_=fs(1)`} {
		source := readDirSource(t, `package main;import(fs "os";old "io/ioutil");var _=fs.ErrNotExist;func main(){`+decl+`;_,_=old.ReadFile("missing")}`)
		cu := discardUnit(t, "main.go", source)
		after, _ := applyReadDir(t, &simplification.PreferOsReadFile{}, cu)
		require.Same(t, cu, after)
	}
	// A receiver's implicit type parameter is also a local type binding.
	source := readDirSource(t, `package main;import(fs "os";old "io/ioutil");var _=fs.ErrNotExist;type Box[T any]struct{};func (b Box[fs]) read(){_,_=old.ReadFile("missing")}`)
	cu := discardUnit(t, "main.go", source)
	after, _ := applyReadDir(t, &simplification.PreferOsReadFile{}, cu)
	require.Same(t, cu, after)
}

func TestImportReviewParallelComposition(t *testing.T) {
	shared := importReviewRecipes()
	for i := 0; i < 12; i++ {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			decl := ""
			if i%2 == 0 {
				decl = "os,rewriteos:=1,2;_,_=os,rewriteos;"
			}
			source := readDirSource(t, `package main;import old "io/ioutil";func f(){`+decl+`_,_=old.ReadFile("missing");_=old.WriteFile("missing",nil,0600)}`)
			cu := discardUnit(t, "main.go", source)
			for _, r := range shared {
				cu, _ = applyReadDir(t, r, cu)
			}
			printed := printer.Print(cu)
			require.NotContains(t, printed, "old.")
			q := "os"
			if i%2 == 0 {
				q = "rewriteos2"
			}
			require.True(t, strings.Contains(printed, q+".ReadFile"))
			require.True(t, strings.Contains(printed, q+".WriteFile"))
		})
	}
}

func TestImportReviewCallEvidenceAndLayout(t *testing.T) {
	for i, c := range []struct{ old, new, target, args string }{
		{"ReadAll", "ReadAll", "io", `strings.NewReader("x")`},
		{"NopCloser", "NopCloser", "io", `strings.NewReader("x")`},
		{"ReadFile", "ReadFile", "os", `"missing"`},
		{"WriteFile", "WriteFile", "os", `"missing", /* middle */ []byte("x"), /* mode */ 0600`},
		{"TempFile", "CreateTemp", "os", `"missing", /* pattern */ "x"`},
		{"TempDir", "MkdirTemp", "os", `"missing", /* pattern */ "x"`},
	} {
		t.Run(c.old, func(t *testing.T) {
			imports := `old "io/ioutil"`
			if c.target == "io" {
				imports += `;"strings"`
			}
			source := readDirSource(t, `package main;import(`+imports+`);func f(){`+c.target+`:=1;_=`+c.target+`;old /* selector */ .`+c.old+`(
/* first */ `+c.args+`, // trailing
)}`)
			r := importReviewRecipes()[i]
			original := discardUnit(t, "main.go", source)
			changed, _ := applyReadDir(t, r, original)
			printed := printer.Print(changed)
			body := source[strings.Index(source, "func f()"):]
			expected := strings.ReplaceAll(body, "old.", "rewrite"+c.target+".")
			expected = strings.ReplaceAll(expected, c.old+"(", c.new+"(")
			require.Equal(t, expected, printed[strings.Index(printed, "func f()"):])
			require.Equal(t, readDirTypes(discardUnit(t, "main.go", printed)), readDirTypes(changed))
			require.Equal(t, source, printer.Print(original))
			for _, missing := range []string{"method", "selector", "variable-selector"} {
				cu := discardUnit(t, "main.go", source)
				visitor.Walk(cu, func(tr java.Tree) bool {
					if call, ok := tr.(*java.MethodInvocation); ok && call.Name.Name == c.old {
						id := call.Select.Element.(*java.Identifier)
						switch missing {
						case "method":
							call.MethodType = nil
						case "selector":
							id.Type = nil
						case "variable-selector":
							id.FieldType = &java.JavaTypeVariable{Name: "old"}
						}
					}
					return true
				})
				held, _ := applyReadDir(t, r, cu)
				require.Same(t, cu, held, missing)
			}
		})
	}
}
