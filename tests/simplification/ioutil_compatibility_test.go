/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package simplification_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/stretchr/testify/require"

	"github.com/moderneinc/recipes-go/recipes/simplification"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func ioutilCases() []struct {
	name   string
	recipe recipe.Recipe
	source string
} {
	return []struct {
		name   string
		recipe recipe.Recipe
		source string
	}{
		{"ReadAll", &simplification.PreferIoReadAll{}, `package main; import("io";"io/ioutil"); func f(r io.Reader)([]byte,error){return ioutil.ReadAll(r)}`},
		{"NopCloser", &simplification.PreferIoNopCloser{}, `package main; import("io";"io/ioutil"); func f(r io.Reader)io.ReadCloser{return ioutil.NopCloser(r)}`},
		{"ReadFile", &simplification.PreferOsReadFile{}, `package main; import "io/ioutil";func f(name string)([]byte,error){return ioutil.ReadFile(name)}`},
		{"WriteFile", &simplification.PreferOsWriteFile{}, `package main; import "io/ioutil";func f(name string,data []byte)error{return ioutil.WriteFile(name,data,0644)}`},
		{"TempFile", &simplification.PreferOsCreateTemp{}, `package main; import("os";"io/ioutil");func f(dir,pattern string)(*os.File,error){return ioutil.TempFile(dir,pattern)}`},
		{"TempDir", &simplification.PreferOsMkdirTemp{}, `package main; import "io/ioutil";func f(dir,pattern string)(string,error){return ioutil.TempDir(dir,pattern)}`},
		{"Discard", &simplification.PreferIoDiscard{}, `package main; import "io/ioutil";var sink = ioutil.Discard`},
	}
}

func TestIoutilPreservesUnsupportedModuleVersions(t *testing.T) {
	for _, c := range ioutilCases() {
		for _, version := range []string{"1.12", "1.15", ""} {
			t.Run(c.name+"/"+version, func(t *testing.T) {
				mod := "module example.com/app\n"
				if version != "" {
					mod += "\ngo " + version + "\n"
				}
				test.NewRecipeSpec().WithRecipe(c.recipe).RewriteRun(t,
					test.GoProject("app", test.GoMod(mod), test.Golang(readDirSource(t, c.source))))
			})
		}
	}
}

func TestIoutilHoldsUnknownModuleAndUsesNearestModule(t *testing.T) {
	for _, c := range ioutilCases() {
		t.Run(c.name+"/unknown", func(t *testing.T) {
			test.NewRecipeSpec().WithRecipe(c.recipe).RewriteRun(t, test.Golang(readDirSource(t, c.source)))
		})
		t.Run(c.name+"/nested-old-module", func(t *testing.T) {
			test.NewRecipeSpec().WithRecipe(c.recipe).RewriteRun(t,
				test.GoProject("root", test.GoMod("module example.com/root\n\ngo 1.25\n")),
				test.GoProject("root/legacy", test.GoMod("module example.com/legacy\n\ngo 1.15\n"), test.Golang(readDirSource(t, c.source))))
		})
	}
}

func TestIoutilSupportedModuleAndAttribution(t *testing.T) {
	replacements := map[string]string{"ReadAll": "io.ReadAll", "NopCloser": "io.NopCloser", "ReadFile": "os.ReadFile", "WriteFile": "os.WriteFile", "TempFile": "os.CreateTemp", "TempDir": "os.MkdirTemp", "Discard": "io.Discard"}
	for _, c := range ioutilCases() {
		t.Run(c.name, func(t *testing.T) {
			source := readDirSource(t, c.source)
			cu, err := parser.NewGoParser().Parse("main.go", source)
			require.NoError(t, err)
			originalTypes := readDirTypes(cu)
			after, _ := applyReadDir(t, c.recipe.(recipe.ScanningRecipe), cu)
			require.NotSame(t, cu, after)
			require.Contains(t, printer.Print(after), replacements[c.name])
			fresh, err := parser.NewGoParser().Parse("main.go", printer.Print(after))
			require.NoError(t, err)
			require.Equal(t, readDirTypes(fresh), readDirTypes(after))
			require.Equal(t, originalTypes, readDirTypes(cu))
			require.Equal(t, source, printer.Print(cu))
			again, _ := applyReadDir(t, c.recipe.(recipe.ScanningRecipe), after)
			require.Same(t, after, again)
		})
	}
}

func TestIoutilVendorAndNestedModuleBoundaries(t *testing.T) {
	for _, c := range ioutilCases() {
		t.Run(c.name+"/vendor", func(t *testing.T) {
			test.NewRecipeSpec().WithRecipe(c.recipe).RewriteRun(t,
				test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.25\n"), test.Golang(readDirSource(t, c.source)).WithPath("vendor/example.com/dep/main.go")))
		})
		t.Run(c.name+"/missing-nested-directive", func(t *testing.T) {
			test.NewRecipeSpec().WithRecipe(c.recipe).RewriteRun(t,
				test.GoProject("root", test.GoMod("module example.com/root\n\ngo 1.25\n")),
				test.GoProject("root/legacy", test.GoMod("module example.com/legacy\n"), test.Golang(readDirSource(t, c.source))))
		})
		t.Run(c.name+"/alias-on-old-module", func(t *testing.T) {
			source := strings.ReplaceAll(strings.ReplaceAll(c.source, `"io/ioutil"`, `legacy "io/ioutil"`), "ioutil.", "legacy.")
			test.NewRecipeSpec().WithRecipe(c.recipe).RewriteRun(t,
				test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.15\n"), test.Golang(readDirSource(t, source))))
		})
	}
}

func TestIoutilParallelExecutions(t *testing.T) {
	for _, c := range ioutilCases() {
		source := readDirSource(t, c.source)
		for i := 0; i < 8; i++ {
			t.Run(fmt.Sprintf("%s/%d", c.name, i), func(t *testing.T) {
				t.Parallel()
				cu, err := parser.NewGoParser().Parse("main.go", source)
				require.NoError(t, err)
				after, _ := applyReadDir(t, c.recipe.(recipe.ScanningRecipe), cu)
				require.NotEqual(t, source, printer.Print(after))
				require.NotContains(t, printer.Print(after), "ioutil.")
				require.Equal(t, source, printer.Print(cu))
			})
		}
	}
}
