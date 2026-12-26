/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/style"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
	"github.com/stretchr/testify/assert"
)

func TestAuditBindAllInterfacesEmptyHost(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.AuditBindAllInterfaces{})
	test.ExpectDataTable(spec, style.BindAllInterfacesTable, func(t *testing.T, rows []style.BindAllInterfacesRow) {
		assert.Equal(t, []style.BindAllInterfacesRow{
			{SourcePath: "test.go", Call: "http.ListenAndServe", Address: ":8080"},
		}, rows)
	})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "net/http"

			func main() {
				http.ListenAndServe(":8080", nil)
			}
		`, `
			package main

			import "net/http"

			func main() {
				/*~~(This listens on every network interface, so other machines may be able to reach it. Bind to a host such as `+"`127.0.0.1`"+` to keep it local.)~~>*/http.ListenAndServe(":8080", nil)
			}
		`),
	)
}

func TestAuditBindAllInterfacesZeroHost(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.AuditBindAllInterfaces{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "net"

			func main() {
				net.Listen("tcp", "0.0.0.0:9000")
			}
		`, `
			package main

			import "net"

			func main() {
				/*~~(This listens on every network interface, so other machines may be able to reach it. Bind to a host such as `+"`127.0.0.1`"+` to keep it local.)~~>*/net.Listen("tcp", "0.0.0.0:9000")
			}
		`),
	)
}

func TestAuditBindAllInterfacesExplicitHostNoChange(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.AuditBindAllInterfaces{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "net"

			func main() {
				net.Listen("tcp", "127.0.0.1:9000")
			}
		`),
	)
}
