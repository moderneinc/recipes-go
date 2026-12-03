/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/style"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func TestFindDeprecatedAtomicFunctionsAddInt32(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.FindDeprecatedAtomicFunctions{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "sync/atomic"

			func f() {
				var x int32
				atomic.AddInt32(&x, 1)
			}
		`, `
			package main

			import "sync/atomic"

			func f() {
				var x int32
				/*~~(sync/atomic migration candidate; review declarations and all uses before adopting typed atomics)~~>*/atomic.AddInt32(&x, 1)
			}
		`),
	)
}

func TestFindDeprecatedAtomicFunctionsLoadInt64(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.FindDeprecatedAtomicFunctions{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "sync/atomic"

			func f() {
				var x int64
				_ = atomic.LoadInt64(&x)
			}
		`, `
			package main

			import "sync/atomic"

			func f() {
				var x int64
				_ = /*~~(sync/atomic migration candidate; review declarations and all uses before adopting typed atomics)~~>*/atomic.LoadInt64(&x)
			}
		`),
	)
}

func TestFindDeprecatedAtomicFunctionsNoChangeTypeSafe(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.FindDeprecatedAtomicFunctions{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "sync/atomic"

			func f() {
				var x atomic.Int32
				x.Add(1)
			}
		`),
	)
}

func TestFindDeprecatedAtomicFunctionsNoChangeOtherPkg(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.FindDeprecatedAtomicFunctions{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "fmt"

			func f() {
				fmt.Println("hello")
			}
		`),
	)
}

func TestFindDeprecatedAtomicFunctionsStoreInt32(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.FindDeprecatedAtomicFunctions{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "sync/atomic"

			func f() {
				var x int32
				atomic.StoreInt32(&x, 42)
			}
		`, `
			package main

			import "sync/atomic"

			func f() {
				var x int32
				/*~~(sync/atomic migration candidate; review declarations and all uses before adopting typed atomics)~~>*/atomic.StoreInt32(&x, 42)
			}
		`),
	)
}

func TestFindDeprecatedAtomicFunctionsCompareAndSwapInt64(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.FindDeprecatedAtomicFunctions{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "sync/atomic"

			func f() {
				var x int64
				atomic.CompareAndSwapInt64(&x, 0, 1)
			}
		`, `
			package main

			import "sync/atomic"

			func f() {
				var x int64
				/*~~(sync/atomic migration candidate; review declarations and all uses before adopting typed atomics)~~>*/atomic.CompareAndSwapInt64(&x, 0, 1)
			}
		`),
	)
}

func TestFindDeprecatedAtomicFunctionsAliasRegression(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.FindDeprecatedAtomicFunctions{})
	spec.RewriteRun(t, test.Golang(`package p
import a "sync/atomic"
func f(){var x int32; a.AddInt32(&x,1)}
`, `package p
import a "sync/atomic"
func f(){var x int32; /*~~(sync/atomic migration candidate; review declarations and all uses before adopting typed atomics)~~>*/a.AddInt32(&x,1)}
`))
}
func TestFindDeprecatedAtomicFunctionsShadowRegression(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.FindDeprecatedAtomicFunctions{})
	spec.RewriteRun(t, test.Golang(`package p
type other struct{}
func(other) AddInt32(*int32,int32)int32{return 0}
func f(){atomic:=other{};var x int32;atomic.AddInt32(&x,1)}
`))
}
