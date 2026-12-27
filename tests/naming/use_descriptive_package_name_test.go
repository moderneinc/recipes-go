/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package naming_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/naming"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func TestUseDescriptivePackageNameUtils(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&naming.UseDescriptivePackageName{})
	spec.RewriteRun(t,
		test.Golang(`
			package utils

			func Helper() {}
		`, `
			package /*~~(`+"`utils`"+` doesn't say what this package is for, so unrelated code tends to pile up in it. Name it after what it provides.)~~>*/utils

			func Helper() {}
		`),
	)
}

func TestUseDescriptivePackageNameCommon(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&naming.UseDescriptivePackageName{})
	spec.RewriteRun(t,
		test.Golang(`
			package common

			func Do() {}
		`, `
			package /*~~(`+"`common`"+` doesn't say what this package is for, so unrelated code tends to pile up in it. Name it after what it provides.)~~>*/common

			func Do() {}
		`),
	)
}

func TestUseDescriptivePackageNameNoChangeHttp(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&naming.UseDescriptivePackageName{})
	spec.RewriteRun(t,
		test.Golang(`
			package http

			func Get() {}
		`),
	)
}

func TestUseDescriptivePackageNameNoChangeMain(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&naming.UseDescriptivePackageName{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			func main() {}
		`),
	)
}
