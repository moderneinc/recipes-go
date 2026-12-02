/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package simplification_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/simplification"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func TestPreferOsCreateTemp(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&simplification.PreferOsCreateTemp{})
	spec.RewriteRun(t,
		test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.16\n"), test.Golang(`
			package main

			import (
				"io/ioutil"
				"os"
			)

			func f() (*os.File, error) {
				return ioutil.TempFile("", "prefix")
			}
		`, `
			package main

			import (
				"os"
			)

			func f() (*os.File, error) {
				return os.CreateTemp("", "prefix")
			}
		`)),
	)
}
