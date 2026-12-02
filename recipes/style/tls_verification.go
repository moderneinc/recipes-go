/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style

import (
	"strings"

	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
)

func isVendoredGoSource(sourcePath string) bool {
	path := "/" + strings.ReplaceAll(sourcePath, "\\", "/")
	return strings.Contains(path, "/vendor/")
}

func isPredeclared(expression java.Expression, name string) bool {
	identifier, ok := expression.(*java.Identifier)
	return ok && identifier.Name == name && java.FindMarker[golang.Builtin](identifier.Markers) != nil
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
