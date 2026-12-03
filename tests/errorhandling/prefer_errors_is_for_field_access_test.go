/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package errorhandling_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/errorhandling"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func TestPreferErrorsIsForFieldAccessEqual(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsForFieldAccess{})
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

func TestPreferErrorsIsForFieldAccessNotEqual(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsForFieldAccess{})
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

func TestPreferErrorsIsForFieldAccessEOFAddsErrorsImport(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsForFieldAccess{})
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

func TestPreferErrorsIsForFieldAccessNoChangeNil(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsForFieldAccess{})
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

func TestPreferErrorsIsForFieldAccessNoChangeNonSentinel(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsForFieldAccess{})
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

// Skips a non-error field comparison that only matched by an Err* field name.
func TestPreferErrorsIsForFieldAccessNoChangeNonError(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsForFieldAccess{})
	spec.RewriteRun(t,
		test.GoMod("module example.com/test\ngo 1.13\n"),
		test.Golang(`
			package main

			type C struct{ ErrThreshold int }

			func f(c C, n int) bool {
				return n == c.ErrThreshold
			}
		`),
	)
}

func TestPreferErrorsIsForFieldAccessPreservesEvaluation(t *testing.T) {
	for _, comparison := range []string{"box().EOF == next()", "box().EOF != <-ch"} {
		src := `package p
import "io"
var ch chan error
func box() struct{EOF error} {return struct{EOF error}{io.EOF}}
func next() error {return io.EOF}
func f() bool {return ` + comparison + `}
`
		test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsForFieldAccess{}).RewriteRun(t,
			test.GoMod("module example.com/p\ngo 1.13\n"), test.Golang(src))
	}
}

func TestPreferErrorsIsForFieldAccessModuleAndBindingHolds(t *testing.T) {
	const src = "package p\nimport \"io\"\nfunc f(err error) bool {return err == io.EOF}\n"
	for _, mod := range []string{"", "module example.com/p\ngo 1.12\n"} {
		sources := []test.Sources{test.Golang(src)}
		if mod != "" {
			sources = append(sources, test.GoMod(mod))
		}
		test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsForFieldAccess{}).RewriteRun(t, sources...)
	}
	test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsForFieldAccess{}).RewriteRun(t,
		test.GoMod("module example.com/p\ngo 1.13\n"), test.Golang(src).WithPath("f.go"),
		test.Golang("package p\nvar errors = 1\n").WithPath("sibling.go"))
}

func TestPreferErrorsIsForFieldAccessLeftStructFieldHeld(t *testing.T) {
	// A field load can dereference and panic before next() runs. Only a proven
	// imported package field is safe to move into the second argument.
	test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsForFieldAccess{}).RewriteRun(t,
		test.GoMod("module example.com/p\ngo 1.13\n"), test.Golang(`package p
 type box struct {EOF error}
 func next() error {return nil}
 func f(b *box) bool {return b.EOF == next()}
 `))
}
