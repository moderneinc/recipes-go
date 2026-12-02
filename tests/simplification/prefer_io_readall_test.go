/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package simplification_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/simplification"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func TestPreferIoReadAll(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&simplification.PreferIoReadAll{})
	spec.RewriteRun(t,
		test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.16\n"), test.Golang(`
			package main

			import (
				"io"
				"io/ioutil"
			)

			func f(r io.Reader) ([]byte, error) {
				return ioutil.ReadAll(r)
			}
		`, `
			package main

			import (
				"io"
			)

			func f(r io.Reader) ([]byte, error) {
				return io.ReadAll(r)
			}
		`)),
	)
}
