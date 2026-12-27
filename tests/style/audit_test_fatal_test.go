/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/style"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func TestAuditTestFatal(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.AuditTestFatal{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "testing"

			func TestFoo(t *testing.T) {
				t.Fatal("fail")
			}
		`, `
			package main

			import "testing"

			func TestFoo(t *testing.T) {
				/*~~(`+"`t.Fatal`"+` only stops the test from the goroutine that runs it. In any other goroutine, call `+"`t.Error`"+` and return.)~~>*/t.Fatal("fail")
			}
		`),
	)
}

func TestAuditTestFatalf(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.AuditTestFatal{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "testing"

			func TestFoo(t *testing.T) {
				t.Fatalf("got %d", 1)
			}
		`, `
			package main

			import "testing"

			func TestFoo(t *testing.T) {
				/*~~(`+"`t.Fatalf`"+` only stops the test from the goroutine that runs it. In any other goroutine, call `+"`t.Error`"+` and return.)~~>*/t.Fatalf("got %d", 1)
			}
		`),
	)
}

func TestAuditTestFatalNoChangeError(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.AuditTestFatal{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "testing"

			func TestFoo(t *testing.T) {
				t.Error("fail")
			}
		`),
	)
}
