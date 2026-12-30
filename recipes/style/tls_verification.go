/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style

import (
	"strings"

	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
)

func isVendoredGoSource(sourcePath string) bool {
	path := "/" + strings.ReplaceAll(sourcePath, "\\", "/")
	return strings.Contains(path, "/vendor/")
}

func isPredeclared(expression java.Expression, name string) bool {
	identifier, ok := expression.(*java.Identifier)
	if !ok || identifier.Name != name {
		return false
	}
	if name == "nil" {
		return identifier.FieldType == nil && matcher.GetFullyQualifiedName(identifier.Type) == "untyped nil"
	}
	binding := identifier.FieldType
	const publicStaticFinal = 1 | 8 | 16
	return binding != nil && binding.Name == name &&
		matcher.GetFullyQualifiedName(binding.Owner) == "builtin" &&
		binding.FlagsBitMap&publicStaticFinal == publicStaticFinal
}

func tlsFieldName(kv *golang.KeyValue) string {
	if name, ok := kv.Key.(*java.Identifier); ok {
		return name.Name
	}
	return ""
}

func hasCustomTlsVerifier(c *golang.Composite) bool {
	for _, element := range c.Elements.Elements {
		field, ok := element.Element.(*golang.KeyValue)
		if !ok {
			continue
		}
		name := tlsFieldName(field)
		if (name == "VerifyConnection" || name == "VerifyPeerCertificate") && !isPredeclared(field.Value.Element, "nil") {
			return true
		}
	}
	return false
}
