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
	recipe.Base
}

func (r *EnforceTlsVerification) Name() string {
	return "org.openrewrite.golang.codequality.EnforceTlsVerification"
}
func (r *EnforceTlsVerification) DisplayName() string {
	return "Enforce TLS verification"
}
func (r *EnforceTlsVerification) Description() string {
	return "Enable built-in verification in attributed crypto/tls.Config literals whose InsecureSkipVerify value is the predeclared true constant. " +
		"Leave Go test files, vendored dependencies, custom verification callbacks and dynamic or unresolved values for review. Negate the proven true constant so a shadowed false cannot reverse the repair. " +
		"Requires LSTs that retain predeclared identifier bindings; AuditTlsVerification reports older or incomplete attribution."
}
func (r *EnforceTlsVerification) Tags() []string { return []string{"style", "security"} }

func (r *EnforceTlsVerification) DiagnosticMappings() []diagnostic.Mapping {
	return []diagnostic.Mapping{
		{DiagnosticID: "G402", Tool: diagnostic.GolangciLint, HasFix: false},
	}
}

func (r *EnforceTlsVerification) Editor() recipe.TreeVisitor {
	return visitor.Init(&enforceTlsVerificationVisitor{})
}

type enforceTlsVerificationVisitor struct {
	visitor.GoVisitor
	configuration *golang.Composite
}

func (v *enforceTlsVerificationVisitor) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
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
	if isTlsConfigurationType(c.Type) && !hasCustomTlsVerifier(c) {
		v.configuration = c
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
