/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/style"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func TestAvoidFormatStringVariable(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.AvoidFormatStringVariable{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "fmt"

			func f(userInput string) {
				_ = fmt.Sprintf(userInput)
			}
		`, `
			package main

			import "fmt"

			func f(userInput string) {
				_ = /*~~(This format string isn't a literal. If it contains user input, any `+"`%`"+` in that input is read as a formatting directive. Pass the input as an argument to `+"`%s`"+` instead.)~~>*/fmt.Sprintf(userInput)
			}
		`),
	)
}

func TestAvoidFormatStringVariableNoChangeLiteral(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.AvoidFormatStringVariable{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "fmt"

			func f(name string) {
				_ = fmt.Sprintf("hello %s", name)
			}
		`),
	)
}

func TestAvoidFormatStringVariableNoChangeFprintfLiteral(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.AvoidFormatStringVariable{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import (
				"fmt"
				"io"
			)

			func f(w io.Writer, name string) {
				fmt.Fprintf(w, "hello %s", name)
			}
		`),
	)
}

func TestAvoidFormatStringVariableFprintf(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.AvoidFormatStringVariable{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import (
				"fmt"
				"io"
			)

			func f(w io.Writer, userInput string) {
				fmt.Fprintf(w, userInput)
			}
		`, `
			package main

			import (
				"fmt"
				"io"
			)

			func f(w io.Writer, userInput string) {
				/*~~(This format string isn't a literal. If it contains user input, any `+"`%`"+` in that input is read as a formatting directive. Pass the input as an argument to `+"`%s`"+` instead.)~~>*/fmt.Fprintf(w, userInput)
			}
		`),
	)
}
