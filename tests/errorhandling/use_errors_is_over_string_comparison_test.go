/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package errorhandling_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/errorhandling"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func TestUseErrorsIsOverStringComparison(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.UseErrorsIsOverStringComparison{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			func f(err error) bool {
				return err.Error() == "not found"
			}
		`, `
			package main

			func f(err error) bool {
				return /*~~(This check breaks when the wording of the error changes. Use `+"`errors.Is`"+` or `+"`errors.As`"+` instead.)~~>*/err.Error() == "not found"
			}
		`),
	)
}

func TestUseErrorsIsOverStringComparisonNoChangeSentinel(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.UseErrorsIsOverStringComparison{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "errors"

			var ErrNotFound = errors.New("not found")

			func f(err error) bool {
				return err == ErrNotFound
			}
		`),
	)
}
