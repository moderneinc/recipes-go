/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/style"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func TestAuditExecCommand(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.AuditExecCommand{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "os/exec"

			func f() {
				exec.Command("ls", "-la")
			}
		`, `
			package main

			import "os/exec"

			func f() {
				/*~~(This runs an external command. Untrusted input in its arguments can lead to command injection, so validate it first.)~~>*/exec.Command("ls", "-la")
			}
		`),
	)
}

func TestAuditExecCommandNoChange(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.AuditExecCommand{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "fmt"

			func f() {
				fmt.Println("command")
			}
		`),
	)
}
