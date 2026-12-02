/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package simplification_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/simplification"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func TestDiscardPreservesRepositoryWithWritesOrAddresses(t *testing.T) {
	read := readDirSource(t, `package main; import("io";"io/ioutil"); var sink io.Writer = ioutil.Discard`)
	for _, c := range []struct{ name, source, path string }{
		{"parenthesized-write", `package main; import "io"; func change(w io.Writer){(io.Discard)=w}`, "change.go"},
		{"select-write", `package main; import "io"; func change(c <-chan io.Writer){select{case io.Discard=<-c:}}`, "change.go"},
		{"target-write", `package main; import "io"; func change(w io.Writer){io.Discard=w}`, "change.go"},
		{"source-write", `package main; import("io";"io/ioutil"); func change(w io.Writer){ioutil.Discard=w}`, "change.go"},
		{"tuple-write", `package main; import("io";"io/ioutil"); func change(w io.Writer){io.Discard,ioutil.Discard=w,w}`, "change.go"},
		{"range-write", `package main; import "io"; func change(ws []io.Writer){for _,io.Discard=range ws{}}`, "change.go"},
		{"target-address", `package main; import "io"; var pointer = &io.Discard`, "change.go"},
		{"source-address", `package main; import "io/ioutil"; var pointer = &((ioutil.Discard))`, "change.go"},
		{"alias-write", `package main; import output "io"; func change(w output.Writer){output.Discard=w}`, "change.go"},
		{"dot-import-write", `package main; import . "io"; func change(w Writer){Discard=w}`, "change.go"},
		{"test-write", `package main; import "io"; func change(w io.Writer){io.Discard=w}`, "change_test.go"},
		{"vendor-write", `package main; import "io"; func change(w io.Writer){io.Discard=w}`, "vendor/example.com/helper/change.go"},
	} {
		t.Run(c.name, func(t *testing.T) {
			test.NewRecipeSpec().WithRecipe(&simplification.PreferIoDiscard{}).RewriteRun(t,
				test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.16\n"), test.Golang(read).WithPath("read.go"), test.Golang(readDirSource(t, c.source)).WithPath(c.path)))
		})
	}
}

func TestDiscardReadOnlyImportForms(t *testing.T) {
	for _, c := range []struct{ name, before, after string }{
		{"existing-target-alias", `package main;import(out "io";legacy "io/ioutil");var sink out.Writer=legacy.Discard`, `package main;import(out "io");var sink out.Writer=out.Discard`},
		{"fresh-qualifier", `package main;import "io/ioutil";func f(io int){_=io;_=ioutil.Discard}`, `package main;import(rewriteio "io");func f(io int){_=io;_=rewriteio.Discard}`},
		{"unrelated-field-write", `package main;import("io";"io/ioutil");type fake struct{Discard io.Writer};func f(){x:=fake{};x.Discard=nil;_=ioutil.Discard}`, `package main;import("io");type fake struct{Discard io.Writer};func f(){x:=fake{};x.Discard=nil;_=io.Discard}`},
		{"read-in-map-key", `package main;import("io";"io/ioutil");func f(m map[io.Writer]int){m[ioutil.Discard]=1}`, `package main;import("io");func f(m map[io.Writer]int){m[io.Discard]=1}`},
		{"alias", `package main;import legacy "io/ioutil";var sink=legacy.Discard`, `package main;import ("io");var sink=io.Discard`},
	} {
		t.Run(c.name, func(t *testing.T) {
			test.NewRecipeSpec().WithRecipe(&simplification.PreferIoDiscard{}).RewriteRun(t,
				test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.16\n"), test.Golang(readDirSource(t, c.before), readDirSource(t, c.after))))
		})
	}
}

func TestDiscardPreservesDotImportUntilImportUsageIsProven(t *testing.T) {
	test.NewRecipeSpec().WithRecipe(&simplification.PreferIoDiscard{}).RewriteRun(t,
		test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.16\n"), test.Golang(readDirSource(t, `package main;import . "io/ioutil";var sink=Discard`))))
}

func TestDiscardPreservesShadowedExistingQualifier(t *testing.T) {
	test.NewRecipeSpec().WithRecipe(&simplification.PreferIoDiscard{}).RewriteRun(t,
		test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.16\n"), test.Golang(readDirSource(t, `package main;import("io";"io/ioutil");var sink io.Writer;func f(io int){_=io;sink=ioutil.Discard}`))))
}
