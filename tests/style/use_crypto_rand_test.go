/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/style"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func TestUseCryptoRandIntn(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.UseCryptoRand{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "math/rand"

			func f() int {
				return rand.Intn(10)
			}
		`, `
			package main

			import "math/rand"

			func f() int {
				return /*~~(Values from `+"`math/rand`"+` can be predicted. Use `+"`crypto/rand`"+` for tokens, keys and anything else that has to stay secret.)~~>*/rand.Intn(10)
			}
		`),
	)
}

func TestUseCryptoRandFloat64(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.UseCryptoRand{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "math/rand"

			func f() float64 {
				return rand.Float64()
			}
		`, `
			package main

			import "math/rand"

			func f() float64 {
				return /*~~(Values from `+"`math/rand`"+` can be predicted. Use `+"`crypto/rand`"+` for tokens, keys and anything else that has to stay secret.)~~>*/rand.Float64()
			}
		`),
	)
}

func TestUseCryptoRandNoChangeOtherPkg(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.UseCryptoRand{})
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

func TestUseCryptoRandNoChangeCryptoRand(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.UseCryptoRand{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import (
				"crypto/rand"
				"math/big"
			)

			func f(b []byte) (*big.Int, error) {
				if _, err := rand.Read(b); err != nil {
					return nil, err
				}
				return rand.Int(rand.Reader, big.NewInt(10))
			}
		`),
	)
}

func TestUseCryptoRandV2(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.UseCryptoRand{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "math/rand/v2"

			func f() float64 {
				return rand.Float64()
			}
		`, `
			package main

			import "math/rand/v2"

			func f() float64 {
				return /*~~(Values from `+"`math/rand`"+` can be predicted. Use `+"`crypto/rand`"+` for tokens, keys and anything else that has to stay secret.)~~>*/rand.Float64()
			}
		`),
	)
}

func TestUseCryptoRandAliasedImport(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.UseCryptoRand{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import (
				"crypto/rand"
				mrand "math/rand"
			)

			func f(b []byte) int {
				_, _ = rand.Read(b)
				return mrand.Intn(10)
			}
		`, `
			package main

			import (
				"crypto/rand"
				mrand "math/rand"
			)

			func f(b []byte) int {
				_, _ = rand.Read(b)
				return /*~~(Values from `+"`math/rand`"+` can be predicted. Use `+"`crypto/rand`"+` for tokens, keys and anything else that has to stay secret.)~~>*/mrand.Intn(10)
			}
		`),
	)
}
