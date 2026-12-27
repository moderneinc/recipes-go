/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/style"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func TestAvoidLabel(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.AvoidLabel{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			func f() {
			loop:
				for {
					break loop
				}
			}
		`, `
			package main

			func f() {
			/*~~(Go code rarely needs a label. One here suggests that the control flow could be simpler.)~~>*/loop:
				for {
					break loop
				}
			}
		`),
	)
}

func TestAvoidLabelNoChangeWithoutLabel(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.AvoidLabel{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			func f() {
				for {
					break
				}
			}
		`),
	)
}
