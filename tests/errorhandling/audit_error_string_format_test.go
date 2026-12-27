/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package errorhandling_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/errorhandling"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
	"github.com/stretchr/testify/assert"
)

func TestAuditErrorStringFormatCapitalized(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.AuditErrorStringFormat{})
	test.ExpectDataTable(spec, errorhandling.ErrorStringFormatTable, func(t *testing.T, rows []errorhandling.ErrorStringFormatRow) {
		assert.Equal(t, []errorhandling.ErrorStringFormatRow{
			{SourcePath: "test.go", Constructor: "errors.New", Issue: "be capitalized", Message: "Failed to connect"},
		}, rows)
	})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "errors"

			func f() error {
				return errors.New("Failed to connect")
			}
		`, `
			package main

			import "errors"

			func f() error {
				return /*~~(Callers often wrap an error in a longer message, so its text should not be capitalized (ST1005).)~~>*/errors.New("Failed to connect")
			}
		`),
	)
}

func TestAuditErrorStringFormatTrailingPunctuation(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.AuditErrorStringFormat{})
	test.ExpectDataTable(spec, errorhandling.ErrorStringFormatTable, func(t *testing.T, rows []errorhandling.ErrorStringFormatRow) {
		assert.Equal(t, []errorhandling.ErrorStringFormatRow{
			{SourcePath: "test.go", Constructor: "fmt.Errorf", Issue: "end with punctuation", Message: "connection failed."},
		}, rows)
	})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "fmt"

			func f() error {
				return fmt.Errorf("connection failed.")
			}
		`, `
			package main

			import "fmt"

			func f() error {
				return /*~~(Callers often wrap an error in a longer message, so its text should not end with punctuation (ST1005).)~~>*/fmt.Errorf("connection failed.")
			}
		`),
	)
}

func TestAuditErrorStringFormatCleanNoChange(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.AuditErrorStringFormat{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "errors"

			func f() error {
				return errors.New("failed to connect")
			}
		`),
	)
}

func TestAuditErrorStringFormatInitialismNoChange(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.AuditErrorStringFormat{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "errors"

			func f() error {
				return errors.New("TLS handshake failed")
			}
		`),
	)
}
