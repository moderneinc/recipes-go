/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package errorhandling_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/errorhandling"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func TestPreferErrorsIsSimple(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsOverEquality{})
	spec.RewriteRun(t,
		test.GoMod("module example.com/test\ngo 1.13\n"),
		test.Golang(`
			package main

			import "errors"

			var ErrNotFound = errors.New("not found")

			func f(err error) bool {
				return err == ErrNotFound
			}
		`, `
			package main

			import "errors"

			var ErrNotFound = errors.New("not found")

			func f(err error) bool {
				return errors.Is(err, ErrNotFound)
			}
		`),
	)
}

func TestPreferErrorsIsNotEqual(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsOverEquality{})
	spec.RewriteRun(t,
		test.GoMod("module example.com/test\ngo 1.13\n"),
		test.Golang(`
			package main

			import "errors"

			var ErrNotFound = errors.New("not found")

			func f(err error) bool {
				return err != ErrNotFound
			}
		`, `
			package main

			import "errors"

			var ErrNotFound = errors.New("not found")

			func f(err error) bool {
				return !errors.Is(err, ErrNotFound)
			}
		`),
	)
}

func TestPreferErrorsIsEOFAddsErrorsImport(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsOverEquality{})
	spec.RewriteRun(t,
		test.GoMod("module example.com/test\ngo 1.13\n"),
		test.Golang(`
			package main

			import "io"

			func f(err error) bool {
				return err == io.EOF
			}
		`, `
			package main

			import (
				"io"
				"errors"
			)

			func f(err error) bool {
				return errors.Is(err, io.EOF)
			}
		`),
	)
}

func TestPreferErrorsIsNoChangeNilCheck(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsOverEquality{})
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

func TestPreferErrorsIsNoChangeNonError(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsOverEquality{})
	spec.RewriteRun(t,
		test.GoMod("module example.com/test\ngo 1.13\n"),
		test.Golang(`
			package main

			func f(x, y int) bool {
				return x == y
			}
		`),
	)
}

// Skips a comparison that only matched by an Err* name but is an int constant.
func TestPreferErrorsIsNoChangeIntErrConst(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsOverEquality{})
	spec.RewriteRun(t,
		test.GoMod("module example.com/test\ngo 1.13\n"),
		test.Golang(`
			package main

			const ErrLevel = 3

			func f(x int) bool {
				return x == ErrLevel
			}
		`),
	)
}

func TestPreferErrorsIsOverEqualitySharedSafety(t *testing.T) {
	const src = "package p\nimport \"io\"\nvar ErrRead = io.EOF\nfunc f(err error) bool {return err == ErrRead}\n"
	for _, mod := range []string{"", "module example.com/p\ngo 1.12\n"} {
		sources := []test.Sources{test.Golang(src)}
		if mod != "" {
			sources = append(sources, test.GoMod(mod))
		}
		test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsOverEquality{}).RewriteRun(t, sources...)
	}
	test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsOverEquality{}).RewriteRun(t,
		test.GoMod("module example.com/p\ngo 1.13\n"), test.Golang(src).WithPath("f.go"),
		test.Golang("package p\nvar errors = 1\n").WithPath("sibling.go"))
}
