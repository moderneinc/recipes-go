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
	"path"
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

func TestReadDirSiblingImportNames(t *testing.T) {
	for _, tc := range []struct{ name, siblingPath, sibling, qualifier string }{
		{"variable", "sibling.go", "package sample; var os = 1", "rewriteos"},
		{"constant", "sibling.go", "package sample; const os = 1", "rewriteos"},
		{"function", "sibling.go", "package sample; func os() {}", "rewriteos"},
		{"type", "sibling.go", "package sample; type os struct{}", "rewriteos"},
		{"alias", "sibling.go", "package sample; type os = int", "rewriteos"},
		{"grouped variables", "sibling.go", "package sample; var (os = 1; rewriteos = 2)", "rewriteos2"},
		{"grouped constants", "sibling.go", "package sample; const (os = 1; rewriteos = 2; rewriteos2 = 3)", "rewriteos3"},
		{"grouped types", "sibling.go", "package sample; type (os int; rewriteos int)", "rewriteos2"},
		{"test file same package", "sibling_test.go", "package sample; var os = 1", "rewriteos"},
		{"external test package", "sibling_test.go", "package sample_test; var os = 1", "os"},
		{"other directory", "nested/sibling.go", "package sample; var os = 1", "os"},
		{"receiver method", "sibling.go", "package sample; type receiver int; func(receiver) os() {}", "os"},
		{"local variable", "sibling.go", "package sample; func local() { os := 1; _ = os }", "os"},
		{"sibling import", "sibling.go", "package sample; import \"os\"; var home = os.TempDir()", "os"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, reverse := range []bool{false, true} {
				source := readDirSource(t, `package sample; import "io/ioutil"; func names(dir string)([]string,error) { entries,err:=ioutil.ReadDir(dir); if err!=nil{return nil,err}; var names []string; for _,entry:=range entries { names=append(names,entry.Name()) };return names,nil }`)
				inputs := map[string]string{"read.go": source, tc.siblingPath: readDirSource(t, tc.sibling)}
				readDirCompilePackages(t, inputs)
				outputs := readDirRewritePackage(t, inputs, reverse)
				readDirCompilePackages(t, outputs)
				require.Contains(t, outputs["read.go"], tc.qualifier+".ReadDir(dir)")
				require.NotContains(t, outputs["read.go"], "ioutil.ReadDir")
				require.Equal(t, inputs[tc.siblingPath], outputs[tc.siblingPath])
				require.Equal(t, outputs, readDirRewritePackage(t, outputs, !reverse), "second run must be unchanged")
			}
		})
	}
}

func readDirCompilePackages(t *testing.T, sources map[string]string) {
	t.Helper()
	fs := token.NewFileSet()
	packages := map[string][]*ast.File{}
	for name, source := range sources {
		f, err := goparser.ParseFile(fs, name, source, goparser.ParseComments)
		require.NoError(t, err)
		key := path.Dir(name) + ":" + f.Name.Name
		packages[key] = append(packages[key], f)
	}
	for key, files := range packages {
		_, err := (&types.Config{Importer: importer.Default()}).Check("example.com/"+strings.ReplaceAll(key, ":", "/"), fs, files, nil)
		require.NoError(t, err, "whole package must compile")
	}
}

func readDirRewritePackage(t *testing.T, sources map[string]string, reverse bool) map[string]string {
	t.Helper()
	r := &simplification.PreferOsReadDir{}
	ctx := recipe.NewExecutionContext()
	acc := r.InitialValue(ctx)
	scanner := r.Scanner(acc)
	gm, err := parser.ParseGoModFile("go.mod", "module example.com/sample\n\ngo 1.18\n")
	require.NoError(t, err)
	scanner.Visit(gm, ctx)
	names := make([]string, 0, len(sources))
	for name := range sources {
		names = append(names, name)
	}
	sort.Strings(names)
	if reverse {
		sort.Sort(sort.Reverse(sort.StringSlice(names)))
	}
	trees := map[string]*golang.CompilationUnit{}
	p := parser.NewGoParser()
	for _, name := range names {
		cu, err := p.Parse(name, sources[name])
		require.NoError(t, err)
		require.Equal(t, sources[name], printer.Print(cu))
		trees[name] = cu
		scanner.Visit(cu, ctx)
	}
	outputs := map[string]string{}
	for _, name := range names {
		v := r.EditorWithData(acc)
		cu := trees[name]
		after := v.Visit(cu, ctx)
		after = visitor.DrainAfterVisits(v, after, ctx)
		outputs[name] = printer.Print(after)
		require.Equal(t, sources[name], printer.Print(cu), "input tree must stay immutable")
	}
	return outputs
}

func TestReadDirExistingImportTypeShadow(t *testing.T) {
	for _, decl := range []string{
		"type os int",
		"type os = int",
		"type (os int)",
		"type (os = int)",
	} {
		t.Run(decl, func(t *testing.T) {
			source := readDirSource(t, `package sample; import("io/ioutil";"os");func temp()string{return os.TempDir()};func names(dir string)([]string,error){`+decl+`; entries,err:=ioutil.ReadDir(dir);if err!=nil{return nil,err};var names []string;for _,entry:=range entries {names=append(names,entry.Name())};return names,nil}`)
			inputs := map[string]string{"read.go": source}
			readDirCompilePackages(t, inputs)
			outputs := readDirRewritePackage(t, inputs, false)
			readDirCompilePackages(t, outputs)
			require.Equal(t, inputs, outputs, "existing import shadowed by a type must hold")
		})
	}
}

func TestReadDirExistingImportTypeParameterShadow(t *testing.T) {
	source := readDirSource(t, `package sample; import("io/ioutil";"os");func temp()string{return os.TempDir()};func names[os any](dir string)([]string,error){entries,err:=ioutil.ReadDir(dir);if err!=nil{return nil,err};var names []string;for _,entry:=range entries {names=append(names,entry.Name())};return names,nil}`)
	inputs := map[string]string{"read.go": source}
	readDirCompilePackages(t, inputs)
	outputs := readDirRewritePackage(t, inputs, false)
	readDirCompilePackages(t, outputs)
	require.Equal(t, inputs, outputs, "existing import shadowed by a type parameter must hold")
}

func TestReadDirExistingImportReceiverTypeParameterShadow(t *testing.T) {
	source := readDirSource(t, `package sample; import("io/ioutil";"os");func temp()string{return os.TempDir()};type container[T any] struct{};func(c container[os]) names(dir string)([]string,error){entries,err:=ioutil.ReadDir(dir);if err!=nil{return nil,err};var names []string;for _,entry:=range entries {names=append(names,entry.Name())};return names,nil}`)
	inputs := map[string]string{"read.go": source}
	readDirCompilePackages(t, inputs)
	outputs := readDirRewritePackage(t, inputs, false)
	readDirCompilePackages(t, outputs)
	require.Equal(t, inputs, outputs, "existing import shadowed by a receiver type parameter must hold")
}
