/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package errorhandling_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/errorhandling"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func TestAvoidPanicSimple(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.AvoidPanic{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			func main() {
				panic("oops")
			}
		`, `
			package main

			func main() {
				/*~~(A panic that nothing recovers crashes the whole program. Return an error so the caller can handle it.)~~>*/panic("oops")
			}
		`),
	)
}

func TestAvoidPanicNoChangeNoPanic(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.AvoidPanic{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "fmt"

			func main() {
				fmt.Println("hello")
			}
		`),
	)
}

func TestAvoidPanicWithVariable(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.AvoidPanic{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			func main() {
				err := recover()
				if err != nil {
					panic(err)
				}
			}
		`, `
			package main

			func main() {
				err := recover()
				if err != nil {
					/*~~(A panic that nothing recovers crashes the whole program. Return an error so the caller can handle it.)~~>*/panic(err)
				}
			}
		`),
	)
}
