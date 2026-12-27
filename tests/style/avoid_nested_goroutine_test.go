/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/style"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func TestAvoidNestedGoroutine(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.AvoidNestedGoroutine{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			func f() {
				go func() {
					go println("more")
				}()
			}
		`, `
			package main

			func f() {
				go func() {
					/*~~(This goroutine starts inside another one, which makes it hard to tell when each of them ends. Start both from the same function if you can.)~~>*/go println("more")
				}()
			}
		`),
	)
}

func TestAvoidNestedGoroutineNoChangeSingle(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.AvoidNestedGoroutine{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			func f() {
				go println("work")
			}
		`),
	)
}
