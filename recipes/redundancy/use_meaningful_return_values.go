/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package redundancy

import (
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// UseMeaningfulReturnValues finds `return nil, nil` statements where all returned
// values are nil. Returning nil for both a value and an error might indicate
// a missing error or forgotten result.
type UseMeaningfulReturnValues struct {
	recipe.Base
}

func (r *UseMeaningfulReturnValues) Name() string {
	return "org.openrewrite.golang.codequality.UseMeaningfulReturnValues"
}
func (r *UseMeaningfulReturnValues) DisplayName() string {
	return "Use meaningful return values"
}
func (r *UseMeaningfulReturnValues) Description() string {
	return "Find `return nil, nil` where all returned values are nil, which may indicate a missing error or result."
}
func (r *UseMeaningfulReturnValues) Tags() []string { return []string{"cleanup", "redundancy"} }

func (r *UseMeaningfulReturnValues) Editor() recipe.TreeVisitor {
	return visitor.Init(&useMeaningfulReturnValuesVisitor{})
}

type useMeaningfulReturnValuesVisitor struct {
	visitor.GoVisitor
}

func (v *useMeaningfulReturnValuesVisitor) VisitGoReturn(ret *golang.Return, p any) java.J {
	ret = v.GoVisitor.VisitGoReturn(ret, p).(*golang.Return)

	// Must have at least 2 return expressions.
	if len(ret.Expressions) < 2 {
		return ret
	}

	// All expressions must be the identifier "nil".
	for _, rp := range ret.Expressions {
		ident, ok := rp.Element.(*java.Identifier)
		if !ok || ident.Name != "nil" {
			return ret
		}
	}

	return ret.WithMarkers(
		java.MarkupInfo(ret.Markers, "Every value here is `nil`, so the caller gets neither a result nor an error. One of them may be missing."),
	)
}
