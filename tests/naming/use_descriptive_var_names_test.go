/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package naming_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/naming"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func TestUseDescriptiveVarNames(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&naming.UseDescriptiveVarNames{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			var q = 1
		`, `
			package main

			var /*~~(`+"`q`"+` isn't one of the short names Go readers expect, such as `+"`i`"+` or `+"`n`"+`. Use a name that says what it holds.)~~>*/q = 1
		`),
	)
}

func TestUseDescriptiveVarNamesNoChangeConventional(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&naming.UseDescriptiveVarNames{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			var i = 0
		`),
	)
}

func TestUseDescriptiveVarNamesNoChangeLongerName(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&naming.UseDescriptiveVarNames{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			var count = 10
		`),
	)
}
