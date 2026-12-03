/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style

import (
	"fmt"
	"strings"

	"github.com/moderneinc/recipes-go/diagnostic"
	"github.com/moderneinc/recipes-go/recipes/internal/lstutil"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/template"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// EnforceTlsVerification enables built-in verification on proven TLS config
// literals without a custom verifier. Negating the proven predeclared true
// avoids introducing a reference to a potentially shadowed false identifier.
type EnforceTlsVerification struct {
	recipe.ScanningBase
}

func (r *EnforceTlsVerification) Name() string {
	return "org.openrewrite.golang.codequality.EnforceTlsVerification"
}
func (r *EnforceTlsVerification) DisplayName() string {
	return "Enforce TLS verification"
}
func (r *EnforceTlsVerification) Description() string {
	return "Enable built-in verification in attributed crypto/tls.Config literals whose InsecureSkipVerify value is the predeclared true constant. " +
		"Scan all loaded files for configuration identity, copies, Clone, calls and returns before editing. Leave Go test files, vendored dependencies, custom verification callbacks, unknown configuration escapes and dynamic or unresolved values for review. Negate the proven true constant so a shadowed false cannot reverse the repair. " +
		"Requires LSTs that retain predeclared identifier bindings; AuditTlsVerification reports older or incomplete attribution."
}
func (r *EnforceTlsVerification) Tags() []string { return []string{"style", "security"} }

func (r *EnforceTlsVerification) DiagnosticMappings() []diagnostic.Mapping {
	return []diagnostic.Mapping{
		{DiagnosticID: "G402", Tool: diagnostic.GolangciLint, HasFix: false},
	}
}

func (r *EnforceTlsVerification) DataTables() []recipe.DataTableDescriptor {
	return []recipe.DataTableDescriptor{TlsConfigurationHolds.Descriptor()}
}

func (r *EnforceTlsVerification) InitialValue(*recipe.ExecutionContext) any {
	return newTlsConfigProvenance()
}
func (r *EnforceTlsVerification) Scanner(acc any) recipe.TreeVisitor {
	return visitor.Init(&tlsFlow{tlsConfigProvenance: acc.(*tlsConfigProvenance)})
}
func (r *EnforceTlsVerification) EditorWithData(acc any) recipe.TreeVisitor {
	data := acc.(*tlsConfigProvenance)
	data.resolve()
	return visitor.Init(&enforceTlsVerificationVisitor{provenance: data})
}

type enforceTlsVerificationVisitor struct {
	visitor.GoVisitor
	configuration *golang.Composite
	provenance    *tlsConfigProvenance
	sourcePath    string
}

func (v *enforceTlsVerificationVisitor) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	v.sourcePath = cu.SourcePath
	if strings.HasSuffix(cu.SourcePath, "_test.go") || isVendoredGoSource(cu.SourcePath) {
		return cu
	}
	return v.GoVisitor.VisitCompilationUnit(cu, p)
}

var tlsSkipVerifyTrue = template.Expr("tlsSkipVerifyTrue").WithType("bool")
var tlsVerificationEnabled = template.ExpressionTemplate(fmt.Sprintf("!%s", tlsSkipVerifyTrue)).
	Captures(tlsSkipVerifyTrue).Build()

func (v *enforceTlsVerificationVisitor) VisitComposite(c *golang.Composite, p any) java.J {
	previous := v.configuration
	v.configuration = nil
	if reason, scanned := v.provenance.holds[c.ID]; scanned && isTlsConfigurationType(c.Type) {
		if hasCustomTlsVerifier(c) {
			reason = "custom verification callback in configuration literal"
		}
		if reason == "" {
			v.configuration = c
		} else if ctx, ok := p.(*recipe.ExecutionContext); ok {
			for _, e := range c.Elements.Elements {
				if kv, ok := e.Element.(*golang.KeyValue); ok && tlsFieldName(kv) == "InsecureSkipVerify" && isPredeclared(kv.Value.Element, "true") {
					TlsConfigurationHolds.InsertRow(ctx, TlsConfigurationHoldRow{v.sourcePath, c.ID.String(), reason})
					break
				}
			}
		}
	}
	result := v.GoVisitor.VisitComposite(c, p)
	v.configuration = previous
	return result
}

func (v *enforceTlsVerificationVisitor) VisitKeyValue(kv *golang.KeyValue, p any) java.J {
	kv = v.GoVisitor.VisitKeyValue(kv, p).(*golang.KeyValue)
	if v.configuration == nil || tlsFieldName(kv) != "InsecureSkipVerify" {
		return kv
	}
	value, ok := kv.Value.Element.(*java.Identifier)
	if !ok || !isPredeclared(value, "true") {
		return kv
	}
	replacement := tlsVerificationEnabled.Instantiate(template.NewMatchResult().Bind(tlsSkipVerifyTrue, value.WithPrefix(java.EmptySpace)))
	expression, ok := replacement.(java.Expression)
	if !ok {
		return kv
	}
	updated := *kv
	updated.Value.Element = lstutil.SetExprPrefix(expression, value.Prefix)
	return &updated
}
