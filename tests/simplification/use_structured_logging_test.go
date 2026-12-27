/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package simplification_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/simplification"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func TestUseStructuredLoggingPrintln(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&simplification.UseStructuredLogging{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "log"

			func f() {
				log.Println("hello")
			}
		`, `
			package main

			import (
				"log/slog"
			)

			func f() {
				slog.Info("hello")
			}
		`),
	)
}

func TestUseStructuredLoggingPrintf(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&simplification.UseStructuredLogging{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "log"

			func f() {
				log.Printf("hello %s", "world")
			}
		`, `
			package main

			import "log"

			func f() {
				/*~~(The `+"`log`"+` package only writes plain text. For structured logging, use `+"`log/slog`"+`, which needs Go 1.21 or later.)~~>*/log.Printf("hello %s", "world")
			}
		`),
	)
}

func TestUseStructuredLoggingFatal(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&simplification.UseStructuredLogging{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "log"

			func main() {
				log.Fatal("error")
			}
		`, `
			package main

			import "log"

			func main() {
				/*~~(The `+"`log`"+` package only writes plain text. For structured logging, use `+"`log/slog`"+`, which needs Go 1.21 or later.)~~>*/log.Fatal("error")
			}
		`),
	)
}

func TestUseStructuredLoggingNoChangeFmt(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&simplification.UseStructuredLogging{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "fmt"

			func f() {
				fmt.Println("hello")
			}
		`),
	)
}

// A non-string argument is not auto-converted to slog.Info (which needs a string
// message); it is flagged for manual migration instead.
func TestUseStructuredLoggingNoAutoConvertNonString(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&simplification.UseStructuredLogging{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "log"

			func f(err error) {
				log.Println(err)
			}
		`, `
			package main

			import "log"

			func f(err error) {
				/*~~(The `+"`log`"+` package only writes plain text. For structured logging, use `+"`log/slog`"+`, which needs Go 1.21 or later.)~~>*/log.Println(err)
			}
		`),
	)
}
