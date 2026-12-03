/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style_test

import (
	"fmt"
	"go/ast"
	"go/importer"
	goparser "go/parser"
	"go/token"
	"go/types"
	"testing"

	"github.com/moderneinc/recipes-go/recipes/style"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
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

// These cases assert the assignment inventory contract, including values that
// cannot be inferred from a tuple expression. Every fixture is checked by the
// native Go type checker before the recipe sees it.
func TestAuditTlsVerificationAssignmentContract(t *testing.T) {
	for _, tc := range []struct {
		name, setup, assignment string
		bindings                []string
	}{
		{"single_control", "", `cfg.InsecureSkipVerify = true`, []string{"predeclared true"}},
		{"first_position", "", `cfg.InsecureSkipVerify, other.ServerName = true, "host"`, []string{"predeclared true"}},
		{"middle_position", "", `_, cfg.InsecureSkipVerify, other.ServerName = false, true, "host"`, []string{"predeclared true"}},
		{"last_position", "", `_, other.ServerName, cfg.InsecureSkipVerify = true, "host", false`, []string{"predeclared false"}},
		{"interleaved_fields", "", `other.InsecureSkipVerify, unrelated.InsecureSkipVerify, cfg.InsecureSkipVerify = false, true, true`, []string{"predeclared false", "predeclared true"}},
		{"repeated_target", "", `cfg.InsecureSkipVerify, cfg.InsecureSkipVerify = true, false`, []string{"predeclared true", "predeclared false"}},
		{"swap_is_dynamic", "", `cfg.InsecureSkipVerify, other.InsecureSkipVerify = other.InsecureSkipVerify, cfg.InsecureSkipVerify`, []string{"dynamic or unresolved", "dynamic or unresolved"}},
		{"tuple_first", "", `cfg.InsecureSkipVerify, _ = options()`, []string{"dynamic or unresolved"}},
		{"tuple_last", "", `_, cfg.InsecureSkipVerify = options()`, []string{"dynamic or unresolved"}},
		{"tuple_multiple_fields", "", `cfg.InsecureSkipVerify, other.InsecureSkipVerify = options()`, []string{"dynamic or unresolved", "dynamic or unresolved"}},
		{"map_comma_ok", "", `cfg.InsecureSkipVerify, other.InsecureSkipVerify = flags["missing"]`, []string{"dynamic or unresolved", "dynamic or unresolved"}},
		{"assertion_comma_ok", "", `cfg.InsecureSkipVerify, other.InsecureSkipVerify = value.(bool)`, []string{"dynamic or unresolved", "dynamic or unresolved"}},
		{"receive_comma_ok", "", `cfg.InsecureSkipVerify, other.InsecureSkipVerify = <-ch`, []string{"dynamic or unresolved", "dynamic or unresolved"}},
		{"shadowed_constants", `const true = 1 == 2; const false = 1 == 1`, `cfg.InsecureSkipVerify, other.InsecureSkipVerify = true, false`, []string{"user binding", "user binding"}},
		{"shadowed_local", `true := dynamic`, `_, cfg.InsecureSkipVerify = false, true`, []string{"user binding"}},
		{"mixed_certainty", "", `cfg.InsecureSkipVerify, other.InsecureSkipVerify = true, dynamic`, []string{"predeclared true", "user binding"}},
		{"tls_value_receiver", "", `local.InsecureSkipVerify, cfg.ServerName = false, "host"`, []string{"predeclared false"}},
		{"tls_alias", "", `alias.InsecureSkipVerify, cfg.ServerName = true, "host"`, []string{"predeclared true"}},
		{"non_tls_control", "", `unrelated.InsecureSkipVerify, _, cfg.ServerName = true, false, "host"`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := `package fixture
import secure "crypto/tls"
type Alias = secure.Config
type unrelatedConfig struct { InsecureSkipVerify bool }
func options() (bool, bool) { return true, false }
func f(cfg, other *secure.Config, local secure.Config, alias *Alias, unrelated *unrelatedConfig, dynamic bool, flags map[string]bool, value any, ch <-chan bool) {
` + tc.setup + "\n" + tc.assignment + "\n}\n"
			checkTlsAssignmentFixture(t, src)
			cu, err := parser.NewGoParser().Parse("assignment_test.go", src)
			require.NoError(t, err)
			rows := auditTlsAssignmentWithoutChanges(t, cu, src)
			require.Len(t, rows, len(tc.bindings))
			for i, binding := range tc.bindings {
				assert.Equal(t, style.TlsVerificationRow{
					SourcePath: "assignment_test.go", Role: "test", SourceKind: "repository source",
					Kind: "assignment", Usage: tc.assignment, ValueBinding: binding,
					TypeAttribution: "attributed", CustomVerification: "unknown outside literal",
				}, rows[i])
			}
			// A fresh context produces the same inventory; the audit is read-only.
			assert.Equal(t, rows, auditTlsAssignmentWithoutChanges(t, cu, src))
		})
	}
}

func TestAuditTlsVerificationAssignmentAttributionBoundary(t *testing.T) {
	const src = `package fixture
import "crypto/tls"
func f(cfg *tls.Config) {
    cfg.InsecureSkipVerify, cfg.ServerName = true, "host"
}
`
	checkTlsAssignmentFixture(t, src)
	for _, parseOnly := range []bool{false, true} {
		t.Run(fmt.Sprintf("parseOnly=%t", parseOnly), func(t *testing.T) {
			p := parser.NewGoParser()
			p.ParseOnly = parseOnly
			cu, err := p.Parse("vendor/example/config.go", src)
			require.NoError(t, err)
			rows := auditTlsAssignmentWithoutChanges(t, cu, src)
			if parseOnly {
				assert.Empty(t, rows, "an unattributed selector cannot prove a TLS config")
				return
			}
			require.Len(t, rows, 1)
			assert.Equal(t, "attributed", rows[0].TypeAttribution)
			assert.Equal(t, "vendor/example/config.go", rows[0].SourcePath)
			assert.Equal(t, "production", rows[0].Role)
			assert.Equal(t, "vendored dependency", rows[0].SourceKind)
		})
	}
}

func checkTlsAssignmentFixture(t *testing.T, src string) {
	t.Helper()
	fset := token.NewFileSet()
	file, err := goparser.ParseFile(fset, "assignment.go", src, goparser.AllErrors)
	require.NoError(t, err)
	config := types.Config{Importer: importer.Default()}
	_, err = config.Check("fixture", fset, []*ast.File{file}, nil)
	require.NoError(t, err, "assignment fixtures must be valid native Go")
}

func auditTlsAssignmentWithoutChanges(t *testing.T, cu *golang.CompilationUnit, src string) []style.TlsVerificationRow {
	t.Helper()
	require.Equal(t, src, printer.Print(cu), "input must round trip")
	ctx := recipe.NewExecutionContext()
	out := (&style.AuditTlsVerification{}).Editor().Visit(cu, ctx)
	require.Same(t, cu, out, "audit must retain the input identity")
	require.Equal(t, src, printer.Print(cu), "audit must not mutate source")
	var rows []style.TlsVerificationRow
	if store, ok := ctx.GetMessage(recipe.DataTableStoreKey); ok {
		for _, row := range store.(*recipe.InMemoryDataTableStore).GetRows(style.TlsVerificationTable.Descriptor().Name, "") {
			rows = append(rows, row.(style.TlsVerificationRow))
		}
	}
	return rows
}
