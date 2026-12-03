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

func TestAuditTlsVerificationRecordsValueBindingAndSourceRole(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.AuditTlsVerification{})
	test.ExpectDataTable(spec, style.TlsVerificationTable, func(t *testing.T, rows []style.TlsVerificationRow) {
		require.Len(t, rows, 3)
		assert.Equal(t, "predeclared true", rows[0].ValueBinding)
		assert.Equal(t, "predeclared false", rows[1].ValueBinding)
		assert.Equal(t, "user binding", rows[2].ValueBinding)
		for _, row := range rows {
			assert.Equal(t, "transport_test.go", row.SourcePath)
			assert.Equal(t, "test", row.Role)
			assert.Equal(t, "repository source", row.SourceKind)
			assert.Equal(t, "attributed", row.TypeAttribution)
			assert.Equal(t, "none in literal", row.CustomVerification)
		}
	})
	spec.RewriteRun(t, test.Golang(`
        package main
        import secure "crypto/tls"
        func f(skip bool) {
            _ = &secure.Config{InsecureSkipVerify: true}
            _ = &secure.Config{InsecureSkipVerify: false}
            _ = &secure.Config{InsecureSkipVerify: skip}
        }
    `).WithPath("transport_test.go"))
}

func TestAuditTlsVerificationIncludesCallbacksAndAssignments(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.AuditTlsVerification{})
	test.ExpectDataTable(spec, style.TlsVerificationTable, func(t *testing.T, rows []style.TlsVerificationRow) {
		require.Len(t, rows, 2)
		assert.Equal(t, "present or unresolved", rows[0].CustomVerification)
		assert.Equal(t, "literal", rows[0].Kind)
		assert.Equal(t, "assignment", rows[1].Kind)
		assert.Equal(t, "unknown outside literal", rows[1].CustomVerification)
		assert.Equal(t, "predeclared true", rows[1].ValueBinding)
	})
	spec.RewriteRun(t, test.Golang(`
        package main
        import "crypto/tls"
        func f(verify func(tls.ConnectionState) error) {
            cfg := &tls.Config{InsecureSkipVerify: true, VerifyConnection: verify}
            cfg.InsecureSkipVerify = true
        }
    `))
}

func TestAuditTlsVerificationIgnoresUnrelatedTypesAndMapKeys(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.AuditTlsVerification{})
	test.ExpectDataTable(spec, style.TlsVerificationTable, func(t *testing.T, rows []style.TlsVerificationRow) {
		require.Len(t, rows, 1)
		assert.Equal(t, "predeclared true", rows[0].ValueBinding)
	})
	spec.RewriteRun(t, test.Golang(`
        package main
        import "crypto/tls"
        type options struct{ InsecureSkipVerify bool }
        const InsecureSkipVerify = "label"
        func f() {
            cfg := options{InsecureSkipVerify: true}
            cfg.InsecureSkipVerify = true
            _ = map[string]bool{InsecureSkipVerify: true}
            _ = &tls.Config{InsecureSkipVerify: true}
        }
    `))
}

func TestAuditTlsVerificationIncludesParallelAndTupleAssignments(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.AuditTlsVerification{})
	test.ExpectDataTable(spec, style.TlsVerificationTable, func(t *testing.T, rows []style.TlsVerificationRow) {
		require.Len(t, rows, 5)
		assert.Equal(t, "predeclared true", rows[0].ValueBinding)
		assert.Equal(t, "predeclared false", rows[1].ValueBinding)
		assert.Equal(t, "dynamic or unresolved", rows[2].ValueBinding)
		assert.Equal(t, "predeclared false", rows[3].ValueBinding)
		assert.Equal(t, "predeclared true", rows[4].ValueBinding)
		for _, row := range rows {
			assert.Equal(t, "assignment", row.Kind)
			assert.Equal(t, "attributed", row.TypeAttribution)
			assert.Equal(t, "unknown outside literal", row.CustomVerification)
		}
		assert.Equal(t, `cfg.InsecureSkipVerify, cfg.ServerName = options()`, rows[2].Usage)
	})
	spec.RewriteRun(t, test.Golang(`
        package main
        import "crypto/tls"
        type optionsStruct struct{ InsecureSkipVerify bool }
        func options() (bool, string) { return true, "example.com" }
        func f(cfg, other *tls.Config, unrelated *optionsStruct) {
            cfg.InsecureSkipVerify, cfg.ServerName = true, "example.com"
            cfg.ServerName, cfg.InsecureSkipVerify = "example.com", false
            cfg.InsecureSkipVerify, cfg.ServerName = options()
            cfg.InsecureSkipVerify, other.InsecureSkipVerify = false, true
            unrelated.InsecureSkipVerify, cfg.ServerName = true, "example.com"
        }
    `))
}
