/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/style"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func TestEnforceTlsVerificationTrue(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.EnforceTlsVerification{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "crypto/tls"

			func f() *tls.Config {
				return &tls.Config{
					InsecureSkipVerify: true,
				}
			}
		`, `
			package main

			import "crypto/tls"

			func f() *tls.Config {
				return &tls.Config{
					InsecureSkipVerify: !true,
				}
			}
		`),
	)
}

func TestEnforceTlsVerificationNoChangeFalse(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.EnforceTlsVerification{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "crypto/tls"

			func f() *tls.Config {
				return &tls.Config{
					InsecureSkipVerify: false,
				}
			}
		`),
	)
}

func TestEnforceTlsVerificationLeavesUnrelatedStruct(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.EnforceTlsVerification{})
	spec.RewriteRun(t, test.Golang(`
		package main
		type settings struct { InsecureSkipVerify bool }
		func f() settings { return settings{InsecureSkipVerify: true} }
	`))
}

func TestEnforceTlsVerificationLeavesMapEntry(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.EnforceTlsVerification{})
	spec.RewriteRun(t, test.Golang(`
		package main
		const InsecureSkipVerify = "display-label"
		var labels = map[string]bool{InsecureSkipVerify: true}
	`))
}

func TestEnforceTlsVerificationLeavesShadowedBooleans(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.EnforceTlsVerification{})
	spec.RewriteRun(t, test.Golang(`
		package main
		import "crypto/tls"
		func f(true, false bool) *tls.Config {
			return &tls.Config{InsecureSkipVerify: true}
		}
	`))
}

func TestEnforceTlsVerificationLeavesCustomVerifier(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.EnforceTlsVerification{})
	spec.RewriteRun(t, test.Golang(`
		package main
		import "crypto/tls"
		func f(verify func(tls.ConnectionState) error) *tls.Config {
			return &tls.Config{
				InsecureSkipVerify: true,
				VerifyConnection: verify,
			}
		}
	`))
}

func TestEnforceTlsVerificationLeavesGoTestFile(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.EnforceTlsVerification{})
	spec.RewriteRun(t, test.Golang(`
		package main
		import "crypto/tls"
		var config = &tls.Config{InsecureSkipVerify: true}
	`).WithPath("tls_test.go"))
}

func TestEnforceTlsVerificationDoesNotIntroduceShadowedFalse(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.EnforceTlsVerification{})
	spec.RewriteRun(t, test.Golang(`
        package main
        import "crypto/tls"
        const false = 1 == 1
        func f() *tls.Config { return &tls.Config{InsecureSkipVerify: true} }
    `, `
        package main
        import "crypto/tls"
        const false = 1 == 1
        func f() *tls.Config { return &tls.Config{InsecureSkipVerify: !true} }
    `))
}

func TestEnforceTlsVerificationAliasedImportAndElidedLiteral(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.EnforceTlsVerification{})
	spec.RewriteRun(t, test.Golang(`
		package main
		import secure "crypto/tls"
		var configs = []secure.Config{
			{InsecureSkipVerify: /* retain the reason */ true},
		}
	`, `
		package main
		import secure "crypto/tls"
		var configs = []secure.Config{
			{InsecureSkipVerify: /* retain the reason */ !true},
		}
	`))
}

func TestEnforceTlsVerificationLeavesPeerCertificateVerifier(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.EnforceTlsVerification{})
	spec.RewriteRun(t, test.Golang(`
		package main
		import (
			"crypto/tls"
			"crypto/x509"
		)
		func f(verify func([][]byte, [][]*x509.Certificate) error) *tls.Config {
			return &tls.Config{InsecureSkipVerify: true, VerifyPeerCertificate: verify}
		}
	`))
}

func TestEnforceTlsVerificationLeavesVendoredDependency(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.EnforceTlsVerification{})
	spec.RewriteRun(t, test.Golang(`
		package main
		import "crypto/tls"
		var config = &tls.Config{InsecureSkipVerify: true}
	`).WithPath("vendor/example.com/transport/config.go"))
}
