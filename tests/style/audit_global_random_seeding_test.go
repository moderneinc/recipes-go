/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/style"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAuditGlobalRandomSeeding(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.AuditGlobalRandomSeeding{})
	test.ExpectDataTable(spec, style.GlobalRandomSeedingTable, func(t *testing.T, rows []style.GlobalRandomSeedingRow) {
		require.Len(t, rows, 3)
		assert.Equal(t, "1.20", rows[0].ModuleGoVersion)
		assert.Equal(t, "time.Now().UnixNano()", rows[0].SeedExpression)
		assert.True(t, rows[0].Eligible)
		assert.True(t, rows[0].Standalone)
		assert.False(t, rows[0].Vendored)
		assert.Equal(t, "seed argument must be preserved", rows[1].HoldReason)
		assert.False(t, rows[1].Eligible)
		assert.Equal(t, "call is not a standalone statement", rows[2].HoldReason)
		assert.False(t, rows[2].Standalone)
	})
	spec.RewriteRun(t, test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.20\n"), test.Golang(`
  package main
  import (random "math/rand"; "time")
  func f() {
   random.Seed(time.Now().UnixNano())
   random.Seed(1)
   defer random.Seed(time.Now().UnixNano())
   local := random.New(random.NewSource(1))
   local.Seed(time.Now().UnixNano())
  }
 `)))
}
func TestAuditGlobalRandomSeedingUnknownVersion(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.AuditGlobalRandomSeeding{})
	test.ExpectDataTable(spec, style.GlobalRandomSeedingTable, func(t *testing.T, rows []style.GlobalRandomSeedingRow) {
		require.Len(t, rows, 1)
		assert.False(t, rows[0].Eligible)
		assert.Equal(t, "module version unavailable", rows[0].HoldReason)
	})
	spec.RewriteRun(t, test.Golang(`
  package main
  import ("math/rand"; "time")
  func f() { rand.Seed(time.Now().UnixNano()) }
 `))
}
func TestRemoveDeprecatedRandSeedPackageCompatibilityOverride(t *testing.T) {
	test.NewRecipeSpec().WithRecipe(&style.RemoveDeprecatedRandSeed{}).RewriteRun(t,
		test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.24\n"),
			test.Golang(`package main
import ("math/rand"; "time")
func f() { rand.Seed(time.Now().UnixNano()) }
`),
			test.Golang(`//go:debug randautoseed=0
package main
`).WithPath("config.go")))
}
func TestRemoveDeprecatedRandSeedSwitchAndSelect(t *testing.T) {
	clockSeedRun(t, `
	package main

	import ("math/rand"; "time")

	func f(ch chan int) {
		switch 1 {
		case 1:
			rand.Seed(time.Now().UnixNano())
		}
		select {
		case <-ch:
			rand.Seed(time.Now().UnixNano())
		default:
			rand.Seed(time.Now().UnixNano())
		}
	}
 `, `
	package main

	func f(ch chan int) {
		switch 1 {
		case 1:
		}
		select {
		case <-ch:
		default:
		}
	}
 `)
}
