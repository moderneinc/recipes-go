/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package performance_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/performance"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func TestFindChannelCreateInForLoop(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&performance.CreateChannelOutsideLoop{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			func f() {
				for i := 0; i < 10; i++ {
					ch := make(chan int)
					_ = ch
				}
			}
		`, `
			package main

			func f() {
				for i := 0; i < 10; i++ {
					ch := /*~~(This makes a new channel on every pass through the loop. Create it once before the loop if the passes can share it.)~~>*/make(chan int)
					_ = ch
				}
			}
		`),
	)
}

func TestFindChannelCreateInRangeLoop(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&performance.CreateChannelOutsideLoop{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			func f(items []string) {
				for range items {
					ch := make(chan string)
					_ = ch
				}
			}
		`, `
			package main

			func f(items []string) {
				for range items {
					ch := /*~~(This makes a new channel on every pass through the loop. Create it once before the loop if the passes can share it.)~~>*/make(chan string)
					_ = ch
				}
			}
		`),
	)
}

func TestFindChannelCreateNoChangeOutsideLoop(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&performance.CreateChannelOutsideLoop{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			func f() {
				ch := make(chan int)
				_ = ch
			}
		`),
	)
}
