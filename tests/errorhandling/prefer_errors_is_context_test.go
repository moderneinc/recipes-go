/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package errorhandling_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/moderneinc/recipes-go/recipes/errorhandling"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
)

func TestPreferErrorsIsContextCanceledEqual(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsContext{})
	spec.RewriteRun(t,
		test.GoMod("module example.com/test\ngo 1.13\n"),
		test.Golang(`
			package main

			import "context"

			func f(err error) bool {
				return err == context.Canceled
			}
		`, `
			package main

			import (
				"context"
				"errors"
			)

			func f(err error) bool {
				return errors.Is(err, context.Canceled)
			}
		`),
	)
}

func TestPreferErrorsIsContextCanceledNotEqual(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsContext{})
	spec.RewriteRun(t,
		test.GoMod("module example.com/test\ngo 1.13\n"),
		test.Golang(`
			package main

			import "context"

			func f(err error) bool {
				return err != context.Canceled
			}
		`, `
			package main

			import (
				"context"
				"errors"
			)

			func f(err error) bool {
				return !errors.Is(err, context.Canceled)
			}
		`),
	)
}

func TestPreferErrorsIsContextDeadlineEqual(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsContext{})
	spec.RewriteRun(t,
		test.GoMod("module example.com/test\ngo 1.13\n"),
		test.Golang(`
			package main

			import "context"

			func f(err error) bool {
				return err == context.DeadlineExceeded
			}
		`, `
			package main

			import (
				"context"
				"errors"
			)

			func f(err error) bool {
				return errors.Is(err, context.DeadlineExceeded)
			}
		`),
	)
}

func TestPreferErrorsIsContextDeadlineNotEqual(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsContext{})
	spec.RewriteRun(t,
		test.GoMod("module example.com/test\ngo 1.13\n"),
		test.Golang(`
			package main

			import "context"

			func f(err error) bool {
				return err != context.DeadlineExceeded
			}
		`, `
			package main

			import (
				"context"
				"errors"
			)

			func f(err error) bool {
				return !errors.Is(err, context.DeadlineExceeded)
			}
		`),
	)
}

func TestPreferErrorsIsContextSuccessfulAlternativeHasNoHeldRow(t *testing.T) {
	for _, comparison := range []string{
		"Canceled == context.DeadlineExceeded",
		"context.DeadlineExceeded != Canceled",
	} {
		t.Run(comparison, func(t *testing.T) {
			source := fmt.Sprintf(`package p

import "context"

func f(Canceled error) bool {
	return %s
}
`, comparison)
			trees := errorsIsTrees(t, map[string]string{
				"go.mod": "module example.com/p\ngo 1.13\n",
				"f.go":   source,
			})
			out, store := applyErrorsIs(t, &errorhandling.PreferErrorsIsContext{}, trees...)
			for _, tree := range out {
				if _, ok := tree.(*golang.CompilationUnit); ok && !strings.Contains(printer.Print(tree), "errors.Is(Canceled, context.DeadlineExceeded)") {
					t.Fatalf("comparison was not rewritten: %s", printer.Print(tree))
				}
			}
			if rows := store.GetRows(errorhandling.ErrorsIsHeldComparisons.Descriptor().Name, ""); len(rows) != 0 {
				t.Fatalf("rewritten comparison was reported as held: %+v", rows)
			}
		})
	}
}

func TestPreferErrorsIsContextNoChangeNilCheck(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsContext{})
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
func TestPreferErrorsIsContextNoChangeNonError(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsContext{})
	spec.RewriteRun(t,
		test.GoMod("module example.com/test\ngo 1.13\n"),
		test.Golang(`
			package main

			import "context"

			func f(x any) bool {
				return x == context.Canceled
			}
		`),
	)
}
