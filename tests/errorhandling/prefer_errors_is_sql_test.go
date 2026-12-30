/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package errorhandling_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/errorhandling"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func TestPreferErrorsIsSqlNoRowsEqual(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsSqlNoRows{})
	spec.RewriteRun(t,
		test.GoMod("module example.com/test\ngo 1.13\n"),
		test.Golang(`
			package main

			import "database/sql"

			func f(err error) bool {
				return err == sql.ErrNoRows
			}
		`, `
			package main

			import (
				"database/sql"
				"errors"
			)

			func f(err error) bool {
				return errors.Is(err, sql.ErrNoRows)
			}
		`),
	)
}

func TestPreferErrorsIsSqlNoRowsNotEqual(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsSqlNoRows{})
	spec.RewriteRun(t,
		test.GoMod("module example.com/test\ngo 1.13\n"),
		test.Golang(`
			package main

			import "database/sql"

			func f(err error) bool {
				return err != sql.ErrNoRows
			}
		`, `
			package main

			import (
				"database/sql"
				"errors"
			)

			func f(err error) bool {
				return !errors.Is(err, sql.ErrNoRows)
			}
		`),
	)
}

func TestPreferErrorsIsSqlNoRowsNoChangeNil(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsSqlNoRows{})
	spec.RewriteRun(t,
		test.GoMod("module example.com/test\ngo 1.13\n"),
		test.Golang(`
			package main

			func f(err error) bool {
				return err == nil
			}
		`),
	)
}

// Skips a non-error (any) operand.
func TestPreferErrorsIsSqlNoRowsNoChangeNonError(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsSqlNoRows{})
	spec.RewriteRun(t,
		test.GoMod("module example.com/test\ngo 1.13\n"),
		test.Golang(`
			package main

			import "database/sql"

			func f(x any) bool {
				return x == sql.ErrNoRows
			}
		`),
	)
}
