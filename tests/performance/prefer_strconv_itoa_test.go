/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package performance_test

import (
	"fmt"
	"testing"

	"github.com/moderneinc/recipes-go/recipes/performance"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func TestPreferStrconvItoaSimple(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&performance.PreferStrconvItoa{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "fmt"

			func f() string {
				n := 7
				return fmt.Sprintf("%d", n)
			}
		`, `
			package main

			import (
				fmt "strconv"
			)

			func f() string {
				n := 7
				return fmt.Itoa(n)
			}
		`),
	)
}

func TestPreferStrconvItoaNoChangeOtherFormat(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&performance.PreferStrconvItoa{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "fmt"

			func f(n int) string {
				return fmt.Sprintf("%04d", n)
			}
		`),
	)
}

func TestPreferStrconvItoaNoChangeString(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&performance.PreferStrconvItoa{})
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

func TestPreferStrconvItoaHoldsUnsafeValues(t *testing.T) {
	for _, tc := range []struct{ name, decl, value string }{
		{"int64", "var n int64 = 7", "n"},
		{"uint", "var n uint = 7", "n"},
		{"pointer", "n := new(int)", "n"},
		{"pointer_return", "", "value()"},
		{"pointer_field", "s := struct{ N *int }{}", "s.N"},
		{"float", "", "7.0"},
		{"float_constant", "const n = 2.0 + 3.0", "n"},
		{"named", "type N int; var n N = 7", "n"},
		{"interface", "var n any = 7", "n"},
		{"slice", "n := []int{7}", "n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := fmt.Sprintf(`package main
import "fmt"
func value() *int { return new(int) }
func f() string { %s; return fmt.Sprintf("%%d", %s) }
`, tc.decl, tc.value)
			spec := test.NewRecipeSpec().WithRecipe(&performance.PreferStrconvItoa{})
			// The held-candidate audit deduplicates by LST ID across cycles in this context.
			spec.CheckExecutionContextUnchanged = false
			spec.RewriteRun(t, test.Golang(src))
		})
	}
}
