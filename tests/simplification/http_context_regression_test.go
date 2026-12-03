/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package simplification_test

import (
	"github.com/moderneinc/recipes-go/recipes/simplification"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
	"strings"
	"testing"
)

func TestHttpContextPropagatesCaller(t *testing.T) {
	before := readDirSource(t, `package p;import("context";"net/http");func f(ctx context.Context)(*http.Request,error){return http.NewRequest("GET","https://example.com",nil)}`)
	after := strings.Replace(before, "http.NewRequest(", "http.NewRequestWithContext(ctx, ", 1)
	test.NewRecipeSpec().WithRecipe(&simplification.UseHttpNewRequestWithContext{}).RewriteRun(t, test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.13\n"), test.Golang(before, after)))
}
func TestHttpContextDoesNotInventPlaceholder(t *testing.T) {
	before := readDirSource(t, `package p;import "net/http";func f()(*http.Request,error){return http.NewRequest("GET","https://example.com",nil)}`)
	test.NewRecipeSpec().WithRecipe(&simplification.UseHttpNewRequestWithContext{}).RewriteRun(t, test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.13\n"), test.Golang(before)))
}

func TestHttpContextPreservesUnprovenContexts(t *testing.T) {
	for name, source := range map[string]string{
		"two parameters":             `package p;import("context";"net/http");func f(ctx,other context.Context)(*http.Request,error){return http.NewRequest("GET","https://example.com",nil)}`,
		"blank parameter":            `package p;import("context";"net/http");func f(_ context.Context)(*http.Request,error){return http.NewRequest("GET","https://example.com",nil)}`,
		"reassignment":               `package p;import("context";"net/http");func f(ctx context.Context)(*http.Request,error){ctx=context.Background();return http.NewRequest("GET","https://example.com",nil)}`,
		"parenthesized reassignment": `package p;import("context";"net/http");func f(ctx context.Context)(*http.Request,error){(ctx)=context.Background();return http.NewRequest("GET","https://example.com",nil)}`,
		"address":                    `package p;import("context";"net/http");func f(ctx context.Context)(*http.Request,error){pointer:=&ctx;_=pointer;return http.NewRequest("GET","https://example.com",nil)}`,
		"parenthesized address":      `package p;import("context";"net/http");func f(ctx context.Context)(*http.Request,error){pointer:=&((ctx));_=pointer;return http.NewRequest("GET","https://example.com",nil)}`,
		"range assignment":           `package p;import("context";"net/http");func f(ctx context.Context, values []context.Context)(*http.Request,error){for _,ctx=range values{};return http.NewRequest("GET","https://example.com",nil)}`,
		"shadow":                     `package p;import("context";"net/http");func f(ctx context.Context)(*http.Request,error){if true{ctx:=3;_=ctx;return http.NewRequest("GET","https://example.com",nil)};return nil,nil}`,
		"unreferenced shadow":        `package p;import("context";"net/http");func f(ctx context.Context)(*http.Request,error){if ctx:=context.TODO();true{return http.NewRequest("GET","https://example.com",nil)};return nil,nil}`,
		"plain closure":              `package p;import("context";"net/http");func f(ctx context.Context)func()(*http.Request,error){return func()(*http.Request,error){return http.NewRequest("GET","https://example.com",nil)}}`,
		"closure mutation":           `package p;import("context";"net/http");func f(ctx context.Context)(*http.Request,error){func(){ctx=nil}();return http.NewRequest("GET","https://example.com",nil)}`,
		"dot import":                 `package p;import("context";. "net/http");func f(ctx context.Context)(*Request,error){NewRequestWithContext:=3;_=NewRequestWithContext;return NewRequest("GET","https://example.com",nil)}`,
	} {
		t.Run(name, func(t *testing.T) {
			test.NewRecipeSpec().WithRecipe(&simplification.UseHttpNewRequestWithContext{}).RewriteRun(t, test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.13\n"), test.Golang(readDirSource(t, source))))
		})
	}
}
func TestHttpContextPropagatesImportAliasesAndOwnClosureParameters(t *testing.T) {
	for name, source := range map[string]string{
		"aliases":           `package p;import(ctxpkg "context";web "net/http");func f(caller ctxpkg.Context)(*web.Request,error){return web.NewRequest("GET","https://example.com",nil)}`,
		"closure parameter": `package p;import("context";"net/http");var f=func(caller context.Context)(*http.Request,error){return http.NewRequest("GET","https://example.com",nil)}`,
		"same named field":  `package p;import("context";"net/http");type data struct{caller int};func f(caller context.Context)(*http.Request,error){d:=data{};_=d.caller;return http.NewRequest("GET","https://example.com",nil)}`,
	} {
		t.Run(name, func(t *testing.T) {
			before := readDirSource(t, source)
			after := strings.Replace(before, ".NewRequest(", ".NewRequestWithContext(caller, ", 1)
			test.NewRecipeSpec().WithRecipe(&simplification.UseHttpNewRequestWithContext{}).RewriteRun(t, test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.13\n"), test.Golang(before, after)))
		})
	}
}
func TestHttpContextPreservesOldOrUnknownModulesAndOwnedSources(t *testing.T) {
	before := readDirSource(t, `package p;import("context";"net/http");func f(ctx context.Context)(*http.Request,error){return http.NewRequest("GET","https://example.com",nil)}`)
	for _, version := range []string{"1.12", ""} {
		t.Run("version "+version, func(t *testing.T) {
			mod := "module example.com/app\n"
			if version != "" {
				mod += "\ngo " + version + "\n"
			}
			test.NewRecipeSpec().WithRecipe(&simplification.UseHttpNewRequestWithContext{}).RewriteRun(t, test.GoProject("app", test.GoMod(mod), test.Golang(before)))
		})
	}
	for _, path := range []string{"vendor/example.com/client/client.go", "testdata/input.go"} {
		t.Run(path, func(t *testing.T) {
			test.NewRecipeSpec().WithRecipe(&simplification.UseHttpNewRequestWithContext{}).RewriteRun(t, test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.13\n"), test.Golang(before).WithPath(path)))
		})
	}
	test.NewRecipeSpec().WithRecipe(&simplification.UseHttpNewRequestWithContext{}).RewriteRun(t, test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.13\n"), test.Golang("// Code generated by example. DO NOT EDIT.\n"+before)))
	test.NewRecipeSpec().WithRecipe(&simplification.UseHttpNewRequestWithContext{}).RewriteRun(t, test.Golang(before))
}

func TestHttpContextPreservesArgumentComments(t *testing.T) {
	before := readDirSource(t, `package p;import("context";"net/http");func f(ctx context.Context)(*http.Request,error){return http.NewRequest(/* method */ "GET", /* endpoint */ "https://example.com", nil)}`)
	after := strings.Replace(before, "http.NewRequest(", "http.NewRequestWithContext(ctx,", 1)
	test.NewRecipeSpec().WithRecipe(&simplification.UseHttpNewRequestWithContext{}).RewriteRun(t, test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.13\n"), test.Golang(before, after)))
}
func TestHttpContextUsesNearestModuleFloor(t *testing.T) {
	before := readDirSource(t, `package p;import("context";"net/http");func f(ctx context.Context)(*http.Request,error){return http.NewRequest("GET","https://example.com",nil)}`)
	after := strings.Replace(before, "http.NewRequest(", "http.NewRequestWithContext(ctx, ", 1)
	test.NewRecipeSpec().WithRecipe(&simplification.UseHttpNewRequestWithContext{}).RewriteRun(t, test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.13\n"), test.Golang(before, after).WithPath("root.go"), test.GoMod("module example.com/legacy\n\ngo 1.12\n").WithPath("legacy/go.mod"), test.Golang(before).WithPath("legacy/legacy.go")))
}
