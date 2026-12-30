/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style_test

import (
	"github.com/moderneinc/recipes-go/recipes/style"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
	"go/format"
	"testing"
)

func clockSeedRun(t *testing.T, before string, after ...string) {
	t.Helper()
	normalized, err := format.Source([]byte(test.TrimIndent(before)))
	if err != nil {
		t.Fatal(err)
	}
	before = string(normalized)
	test.NewRecipeSpec().WithRecipe(&style.RemoveDeprecatedRandSeed{}).RewriteRun(t,
		test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.20\n"), test.Golang(before, after...)))
}
func formattedSeed(t *testing.T, source string) string {
	t.Helper()
	b, err := format.Source([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
func TestRemoveDeprecatedRandSeed(t *testing.T) {
	clockSeedRun(t, `
  package main

  import (
   "math/rand"
   "time"
  )

  func f() {
   rand.Seed(time.Now().UnixNano())
  }
 `, `
  package main

  func f() {
  }
 `)
}
func TestRemoveDeprecatedRandSeedAliases(t *testing.T) {
	clockSeedRun(t, `
  package main

  import (random "math/rand"; clock "time")

  func f() {
   random.Seed(clock.Now().UnixNano())
  }
 `, `
  package main

  func f() {
  }
 `)
}
func TestRemoveDeprecatedRandSeedDotImport(t *testing.T) {
	clockSeedRun(t, `package main
 import (. "math/rand"; "time")
 func f() { Seed(time.Now().UnixNano()) }
 `)
}
func TestRemoveDeprecatedRandSeedPreservesBehavior(t *testing.T) {
	for name, source := range map[string]string{
		"deliberate":          `package main; import "math/rand"; func main() { rand.Seed(42) }`,
		"side effects":        `package main; import "math/rand"; var calls int; func seed() int64 { calls++; return 42 }; func main() { rand.Seed(seed()) }`,
		"local receiver":      `package main; type generator struct { calls int }; func (g *generator) Seed(value int64) { g.calls++ }; func main() { rand := &generator{}; rand.Seed(42) }`,
		"local rand instance": `package main; import ("math/rand"; "time"); func main() { rand := rand.New(rand.NewSource(1)); rand.Seed(time.Now().UnixNano()) }`,
		"defer":               `package main; import ("math/rand"; "time"); func main() { defer rand.Seed(time.Now().UnixNano()) }`,
		"go":                  `package main; import ("math/rand"; "time"); func main() { go rand.Seed(time.Now().UnixNano()) }`,
		"label":               `package main; import ("math/rand"; "time"); func main() { goto seed; seed: rand.Seed(time.Now().UnixNano()) }`,
		"if init":             `package main; import ("math/rand"; "time"); func main() { if rand.Seed(time.Now().UnixNano()); true {} }`,
		"for init":            `package main; import ("math/rand"; "time"); func main() { for rand.Seed(time.Now().UnixNano()); false; {} }`,
		"intn":                `package main; import "math/rand"; func f() int { return rand.Intn(10) }`,
	} {
		t.Run(name, func(t *testing.T) { clockSeedRun(t, source) })
	}
}
func TestRemoveDeprecatedRandSeedModuleVersion(t *testing.T) {
	const source = `package main; import ("math/rand"; "time"); func f() { rand.Seed(time.Now().UnixNano()) }`
	for name, mod := range map[string]string{
		"old":                            "module example.com/app\n\ngo 1.19\n",
		"toolchain is not module target": "module example.com/app\n\ngo 1.19\ntoolchain go1.25.0\n",
		"no go directive":                "module example.com/app\n",
		"godebug single":                 "module example.com/app\n\ngo 1.24\ngodebug randautoseed=0\n",
		"godebug block":                  "module example.com/app\n\ngo 1.24\ngodebug (\n randseednop=0\n)\n",
		"godebug default":                "module example.com/app\n\ngo 1.24\ngodebug default=go1.19\n",
	} {
		t.Run(name, func(t *testing.T) {
			test.NewRecipeSpec().WithRecipe(&style.RemoveDeprecatedRandSeed{}).RewriteRun(t,
				test.GoProject("app", test.GoMod(mod), test.Golang(formattedSeed(t, source))))
		})
	}
	test.NewRecipeSpec().WithRecipe(&style.RemoveDeprecatedRandSeed{}).RewriteRun(t, test.Golang(formattedSeed(t, source)))
}
func TestRemoveDeprecatedRandSeedCompatibilityOverrides(t *testing.T) {
	for name, source := range map[string]string{
		"directive": `//go:debug randautoseed=0
package main
import ("math/rand"; "time")
func f() { rand.Seed(time.Now().UnixNano()) }`,
		"runtime":         `package main; import ("math/rand"; "time"; "os"); func f() { os.Setenv("GODEBUG", "randautoseed=0"); rand.Seed(time.Now().UnixNano()) }`,
		"runtime unknown": `package main; import ("math/rand"; "time"; "os"); func f(value string) { os.Setenv("GODEBUG", value); rand.Seed(time.Now().UnixNano()) }`,
		"test env":        `package main; import ("math/rand"; "time"; "testing"); func TestSeed(t *testing.T) { t.Setenv("GODEBUG", "randseednop=0"); rand.Seed(time.Now().UnixNano()) }`,
	} {
		t.Run(name, func(t *testing.T) { clockSeedRun(t, source) })
	}
}
func TestRemoveDeprecatedRandSeedNestedModuleAndVendor(t *testing.T) {
	const source = `package main; import ("math/rand"; "time"); func f() { rand.Seed(time.Now().UnixNano()) }`
	test.NewRecipeSpec().WithRecipe(&style.RemoveDeprecatedRandSeed{}).RewriteRun(t,
		test.GoProject("app", test.GoMod("module example.com/app\n\ngo 1.24\n"),
			test.Golang(formattedSeed(t, source)).WithPath("vendor/example.com/lib/lib.go"),
			test.GoMod("module example.com/nested\n\ngo 1.19\n").WithPath("nested/go.mod"),
			test.Golang(formattedSeed(t, source)).WithPath("nested/main.go")))
}
func TestRemoveDeprecatedRandSeedRetainsComments(t *testing.T) {
	clockSeedRun(t, `
			package main

			import ("math/rand"; "time")

			func f() {
				// Initialization policy.
				rand.Seed(/* clock seed */ time.Now().UnixNano()) // keep explanation
				println("ready")
			}
 `, `
			package main

			func f() {
				// Initialization policy.
				/* clock seed */  // keep explanation
				println("ready")
			}
 `)
}
