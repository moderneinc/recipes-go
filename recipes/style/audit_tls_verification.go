/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style

import (
	"strings"

	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

type TlsVerificationRow struct {
	SourcePath         string
	Role               string
	SourceKind         string
	Kind               string
	Usage              string
	ValueBinding       string
	TypeAttribution    string
	CustomVerification string
}

var TlsVerificationTable = recipe.NewDataTable[TlsVerificationRow](
	"org.openrewrite.golang.codequality.AuditTlsVerification$Findings",
	"TLS verification overrides",
	"Explicit crypto/tls.Config verification settings, including secure, dynamic and custom-verifier cases. These are review candidates, not confirmed vulnerabilities.",
	[]recipe.ColumnDescriptor{
		{Name: "sourcePath", DisplayName: "Source path", Description: "File containing the setting.", Type: "String"},
		{Name: "role", DisplayName: "Source role", Description: "Test for Go _test.go files; production otherwise. Non-test integration helpers may still need review.", Type: "String"},
		{Name: "sourceKind", DisplayName: "Source kind", Description: "Repository source or vendored dependency, based on the source path.", Type: "String"},
		{Name: "kind", DisplayName: "Setting kind", Description: "A config literal or field assignment.", Type: "String"},
		{Name: "usage", DisplayName: "Usage", Description: "The field setting as written, including its value.", Type: "String"},
		{Name: "valueBinding", DisplayName: "Value binding", Description: "Proven predeclared true or false, user binding, or dynamic/unresolved. Older LSTs may not retain predeclared bindings.", Type: "String"},
		{Name: "typeAttribution", DisplayName: "Type attribution", Description: "Attributed crypto/tls.Config, or an unresolved Config selector whose qualifier resolves to crypto/tls.", Type: "String"},
		{Name: "customVerification", DisplayName: "Custom verification", Description: "Callback presence in a literal; unknown for a field assignment. This does not prove the callback verifies certificates.", Type: "String"},
	},
)

type AuditTlsVerification struct{ recipe.Base }

func (r *AuditTlsVerification) Name() string {
	return "org.openrewrite.golang.codequality.AuditTlsVerification"
}
func (r *AuditTlsVerification) DisplayName() string { return "Audit TLS verification overrides" }
func (r *AuditTlsVerification) Description() string {
	return "Inventory InsecureSkipVerify fields on crypto/tls.Config literals and assignments without editing source. " +
		"Record test role, binding certainty and custom-verifier context before choosing a repair. " +
		"A true setting may be deliberate testing or custom verification; it is not by itself a confirmed vulnerability. " +
		"Results depend on loaded trees and available type attribution."
}
func (r *AuditTlsVerification) Tags() []string { return []string{"security", "search", "tls"} }
func (r *AuditTlsVerification) DataTables() []recipe.DataTableDescriptor {
	return []recipe.DataTableDescriptor{TlsVerificationTable.Descriptor()}
}
func (r *AuditTlsVerification) Editor() recipe.TreeVisitor {
	return visitor.Init(&auditTlsVerificationVisitor{})
}

type auditTlsVerificationVisitor struct {
	visitor.GoVisitor
	sourcePath string
	role       string
}

func (v *auditTlsVerificationVisitor) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	v.sourcePath, v.role = cu.SourcePath, "production"
	if strings.HasSuffix(cu.SourcePath, "_test.go") {
		v.role = "test"
	}
	return v.GoVisitor.VisitCompilationUnit(cu, p)
}

func (v *auditTlsVerificationVisitor) record(p any, kind, usage string, value java.Expression, attribution, verification string) {
	ctx, ok := p.(*recipe.ExecutionContext)
	if !ok {
		return
	}
	sourceKind := "repository source"
	if isVendoredGoSource(v.sourcePath) {
		sourceKind = "vendored dependency"
	}
	binding := "dynamic or unresolved"
	if isPredeclared(value, "true") {
		binding = "predeclared true"
	} else if isPredeclared(value, "false") {
		binding = "predeclared false"
	} else if identifier, ok := value.(*java.Identifier); ok && identifier.FieldType != nil {
		binding = "user binding"
	}
	TlsVerificationTable.InsertRow(ctx, TlsVerificationRow{
		SourcePath: v.sourcePath, Role: v.role, SourceKind: sourceKind, Kind: kind, Usage: strings.TrimSpace(usage), ValueBinding: binding,
		TypeAttribution: attribution, CustomVerification: verification,
	})
}

func (v *auditTlsVerificationVisitor) VisitComposite(c *golang.Composite, p any) java.J {
	c = v.GoVisitor.VisitComposite(c, p).(*golang.Composite)
	attribution := "attributed"
	if !isTlsConfigurationType(c.Type) {
		// A package-qualified selector remains useful when the imported type itself is unresolved.
		selector, ok := c.TypeExpr.(*java.FieldAccess)
		if !ok || selector.Name.Element == nil || selector.Name.Element.Name != "Config" ||
			!matcher.IsOfClassType(matcher.TypeOfExpression(selector.Target), "crypto/tls") {
			return c
		}
		attribution = "unresolved Config type"
	}
	verifier := "none in literal"
	if hasCustomTlsVerifier(c) {
		verifier = "present or unresolved"
	}
	for _, element := range c.Elements.Elements {
		field, ok := element.Element.(*golang.KeyValue)
		if ok && tlsFieldName(field) == "InsecureSkipVerify" {
			v.record(p, "literal", printer.Print(field), field.Value.Element, attribution, verifier)
		}
	}
	return c
}

func (v *auditTlsVerificationVisitor) VisitAssignment(a *java.Assignment, p any) java.J {
	a = v.GoVisitor.VisitAssignment(a, p).(*java.Assignment)
	if isTlsVerificationField(a.Variable) {
		v.record(p, "assignment", printer.Print(a), a.Value.Element, "attributed", "unknown outside literal")
	}
	return a
}

func (v *auditTlsVerificationVisitor) VisitMultiAssignment(a *golang.MultiAssignment, p any) java.J {
	a = v.GoVisitor.VisitMultiAssignment(a, p).(*golang.MultiAssignment)
	for i, variable := range a.Variables {
		if !isTlsVerificationField(variable.Element) {
			continue
		}
		var value java.Expression
		if len(a.Variables) == len(a.Values) {
			value = a.Values[i].Element
		}
		v.record(p, "assignment", printer.Print(a), value, "attributed", "unknown outside literal")
	}
	return a
}

func isTlsVerificationField(expression java.Expression) bool {
	field, ok := expression.(*java.FieldAccess)
	return ok && field.Name.Element != nil && field.Name.Element.Name == "InsecureSkipVerify" &&
		isTlsConfigurationType(matcher.TypeOfExpression(field.Target))
}

func isTlsConfigurationType(t java.JavaType) bool {
	name := matcher.GetFullyQualifiedName(t)
	return name == "crypto/tls.Config" || name == "*crypto/tls.Config"
}
