/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/style"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func TestFindMapRangeClear(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.FindMapRangeClear{})
	spec.RewriteRun(t,
		test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.21\n"), test.Golang(`
			package main

			func f() {
				m := map[string]int{"a": 1}
				for k := range m {
					delete(m, k)
				}
			}
		`, `
			package main

			func f() {
				m := map[string]int{"a": 1}
				clear(m)
			}
		`)),
	)
}

func TestFindMapRangeClearNoChangeRegularRange(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.FindMapRangeClear{})
	spec.RewriteRun(t,
		test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.21\n"), test.Golang(`
			package main

			func f() {
				m := map[string]int{"a": 1}
				for k, v := range m {
					println(k, v)
				}
			}
		`)),
	)
}
