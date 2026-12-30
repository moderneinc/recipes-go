/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/style"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func TestPreferStrconvQuote(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.PreferStrconvQuote{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "fmt"

			func f(s string) string {
				return fmt.Sprintf("%q", s)
			}
		`, `
			package main

			import (
				"strconv"
			)

			func f(s string) string {
				return strconv.Quote(s)
			}
		`),
	)
}

func TestPreferStrconvQuoteKeepsUnresolvedImportNamedUnlikeItsPath(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.PreferStrconvQuote{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import (
				"fmt"
				"github.com/acme/widgets"
			)

			func f(s string) string {
				widget.Do()
				return fmt.Sprintf("%q", s)
			}
		`, `
			package main

			import (
				"strconv"
				"github.com/acme/widgets"
			)

			func f(s string) string {
				widget.Do()
				return strconv.Quote(s)
			}
		`),
	)
}

func TestPreferStrconvQuoteNoChangeOtherVerb(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.PreferStrconvQuote{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "fmt"

			func f(s string) string {
				return fmt.Sprintf("%s", s)
			}
		`),
	)
}

// Skips a rune argument.
func TestPreferStrconvQuoteNoChangeRune(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.PreferStrconvQuote{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "fmt"

			func f(r rune) string {
				return fmt.Sprintf("%q", r)
			}
		`),
	)
}
