/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package simplification_test

import (
	"go/format"
	"strings"
	"testing"

	"github.com/moderneinc/recipes-go/recipes/simplification"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func TestPreferOsReadDir(t *testing.T) {
	before := readDirSource(t, `package main; import "io/ioutil";func f(dir string) error { entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};for _,entry:=range entries { _=entry.Name();_=entry.IsDir() };return nil }`)
	after := strings.ReplaceAll(before, `import "io/ioutil"`, `import (
 "os"
)`)
	after = strings.ReplaceAll(after, "ioutil.ReadDir", "os.ReadDir")
	test.NewRecipeSpec().WithRecipe(&simplification.PreferOsReadDir{}).RewriteRun(t,
		test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.16\n"), test.Golang(before, readDirSource(t, after))))
}

func TestPreferOsReadDirNoChange(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&simplification.PreferOsReadDir{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "os"

			func f(name string) {
				entries, _ := os.ReadDir(name)
				_ = entries
			}
		`),
	)
}

// Skips a direct return of []os.FileInfo.
func TestPreferOsReadDirNoChangeFileInfoContext(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&simplification.PreferOsReadDir{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import (
				"io/ioutil"
				"os"
			)

			func f(name string) ([]os.FileInfo, error) {
				return ioutil.ReadDir(name)
			}
		`),
	)
}

func TestPreferOsReadDirResultUseSafety(t *testing.T) {
	for name, source := range map[string]string{
		"metadata":        `package main; import "io/ioutil"; func f(dir string) error { entries,err:=ioutil.ReadDir(dir); if err!=nil{return err}; for _,entry:=range entries { _=entry.Mode() }; return nil }`,
		"escape":          `package main; import ("io/ioutil";"os"); func consume(os.FileInfo){};func f(dir string) error { entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};for _,entry:=range entries { consume(entry) };return nil }`,
		"partial results": `package main; import "io/ioutil"; func f(dir string) int { entries,err:=ioutil.ReadDir(dir);_ = err;return len(entries) }`,
	} {
		t.Run(name, func(t *testing.T) {
			test.NewRecipeSpec().WithRecipe(&simplification.PreferOsReadDir{}).RewriteRun(t,
				test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.16\n"), test.Golang(readDirSource(t, source))))
		})
	}
}
func TestPreferOsReadDirOldModule(t *testing.T) {
	test.NewRecipeSpec().WithRecipe(&simplification.PreferOsReadDir{}).RewriteRun(t,
		test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.15\n"), test.Golang(readDirSource(t, `package main; import "io/ioutil";func f(dir string) error { entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};_ =len(entries);return nil }`))))
}

func readDirSource(t *testing.T, source string) string {
	t.Helper()
	b, err := format.Source([]byte(test.TrimIndent(source)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func readDirRun(t *testing.T, before, after string) {
	t.Helper()
	test.NewRecipeSpec().WithRecipe(&simplification.PreferOsReadDir{}).RewriteRun(t,
		test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.16\n"), test.Golang(readDirSource(t, before), readDirSource(t, after))))
}
func TestPreferOsReadDirCompatibleUses(t *testing.T) {
	for name, body := range map[string]string{
		"len":            `_ = len(entries)`,
		"index":          `_ = entries[0].Name(); _ = entries[0].IsDir()`,
		"index range":    `for i:=range entries { _ = entries[i].Name() }`,
		"keyless range":  `for range entries { }`,
		"discard":        `_ = entries`,
		"closure":        `for _,entry:=range entries { f:=func() string {return entry.Name()};_ = f() }`,
		"shadowed entry": `for _,entry:=range entries { _ = entry.Name(); { entry:=struct{Mode int}{1};_ = entry.Mode } }`,
	} {
		t.Run(name, func(t *testing.T) {
			before := `package main;import "io/ioutil";func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};` + body + `;return nil}`
			after := strings.ReplaceAll(strings.ReplaceAll(before, `import "io/ioutil"`, `import ("os")`), "ioutil.ReadDir", "os.ReadDir")
			readDirRun(t, before, after)
		})
	}
}
func TestPreferOsReadDirImportAliases(t *testing.T) {
	readDirRun(t, `package main;import(old "io/ioutil";disk "os");func f()error{entries,err:=old.ReadDir(disk.TempDir());if err!=nil{return err};_=len(entries);return nil}`,
		`package main;import(disk "os");func f()error{entries,err:=disk.ReadDir(disk.TempDir());if err!=nil{return err};_=len(entries);return nil}`)
	readDirRun(t, `package main;import "io/ioutil";func f(dir string)error{os:=1;_=os;entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};_=len(entries);return nil}`,
		`package main;import(rewriteos "os");func f(dir string)error{os:=1;_=os;entries,err:=rewriteos.ReadDir(dir);if err!=nil{return err};_=len(entries);return nil}`)
}
func TestPreferOsReadDirPreservesIncompatibleUses(t *testing.T) {
	for name, source := range map[string]string{
		"slice escape":             `package main;import("io/ioutil";"os");func f(dir string)([]os.FileInfo,error){entries,err:=ioutil.ReadDir(dir);if err!=nil{return nil,err};return entries,nil}`,
		"slice alias":              `package main;import "io/ioutil";func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};alias:=entries;_=alias;return nil}`,
		"nil comparison":           `package main;import "io/ioutil";func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};_=entries==nil;return nil}`,
		"capacity":                 `package main;import "io/ioutil";func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};_=cap(entries);return nil}`,
		"entry function value":     `package main;import "io/ioutil";func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};for _,entry:=range entries{fn:=entry.Name;_=fn};return nil}`,
		"entry assignment":         `package main;import("io/ioutil";"os");func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};for _,entry:=range entries{entry,err=os.Lstat(dir);_=entry.Name()};return nil}`,
		"existing range variable":  `package main;import("io/ioutil";"os");func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};var entry os.FileInfo;for _,entry=range entries{_=entry.Name()};return nil}`,
		"reused result":            `package main;import("io/ioutil";"os");func f(dir string)error{var entries []os.FileInfo;entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};_=len(entries);return nil}`,
		"guard observes result":    `package main;import "io/ioutil";func f(dir string)(int,error){entries,err:=ioutil.ReadDir(dir);if err!=nil{return len(entries),err};return len(entries),nil}`,
		"guard does not terminate": `package main;import "io/ioutil";func f(dir string)int{entries,err:=ioutil.ReadDir(dir);if err!=nil{_=err};return len(entries)}`,
		"shadowed nil":             `package main;import "io/ioutil";func f(dir string)error{var nil error;entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};_=len(entries);return nil}`,
		"shadowed len":             `package main;import "io/ioutil";func f(dir string)error{len:=func(any)int{return 0};entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};_=len(entries);return nil}`,
		"shadowed existing os":     `package main;import("io/ioutil";"os");func temp()string{return os.TempDir()};func f(dir string)error{os:=1;_=os;entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};_=len(entries);return nil}`,
		"dot ioutil":               `package main;import . "io/ioutil";func f(dir string)error{entries,err:=ReadDir(dir);if err!=nil{return err};_=len(entries);return nil}`,
	} {
		t.Run(name, func(t *testing.T) {
			test.NewRecipeSpec().WithRecipe(&simplification.PreferOsReadDir{}).RewriteRun(t,
				test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.16\n"), test.Golang(readDirSource(t, source))))
		})
	}
}
func TestPreferOsReadDirNearestModule(t *testing.T) {
	source := readDirSource(t, `package main;import "io/ioutil";func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};_=len(entries);return nil}`)
	after := readDirSource(t, strings.ReplaceAll(strings.ReplaceAll(source, `import "io/ioutil"`, `import ("os")`), "ioutil.ReadDir", "os.ReadDir"))
	test.NewRecipeSpec().WithRecipe(&simplification.PreferOsReadDir{}).RewriteRun(t,
		test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.26.0\n"), test.Golang(source, after), test.GoMod("module example.com/old\n\ngo 1.15\n").WithPath("old/go.mod"), test.Golang(source).WithPath("old/main.go")))
	for _, mod := range []string{"module example.com/app\n", "module example.com/app\n\ngo 1.15\ntoolchain go1.26.0\n"} {
		test.NewRecipeSpec().WithRecipe(&simplification.PreferOsReadDir{}).RewriteRun(t, test.GoProject("app", test.GoMod(mod), test.Golang(source)))
	}
	test.NewRecipeSpec().WithRecipe(&simplification.PreferOsReadDir{}).RewriteRun(t, test.Golang(source))
	test.NewRecipeSpec().WithRecipe(&simplification.PreferOsReadDir{}).RewriteRun(t, test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.26.0\n"), test.Golang(source).WithPath("vendor/example.org/pkg/file.go")))
}
