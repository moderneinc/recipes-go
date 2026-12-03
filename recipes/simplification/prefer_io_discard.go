/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package simplification

import (
	"github.com/moderneinc/recipes-go/diagnostic"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// PreferIoDiscard replaces `ioutil.Discard` with `io.Discard` (Go 1.16+).
// Staticcheck: SA1019 (deprecated)
type PreferIoDiscard struct {
	ioutilGo116Recipe
}

func (r *PreferIoDiscard) Name() string {
	return "org.openrewrite.golang.codequality.PreferIoDiscard"
}
func (r *PreferIoDiscard) DisplayName() string {
	return "Prefer io.Discard"
}
func (r *PreferIoDiscard) Description() string {
	return "Replace deprecated `ioutil.Discard` with `io.Discard` in modules declaring Go 1.16 or later. Preserve older/unknown modules and vendor directories. Preserve all supplied sources when either Discard variable is assigned, its address is observed, or a Discard binding is unresolved. Unprovided dependencies are outside this scan."
}
func (r *PreferIoDiscard) Tags() []string { return []string{"cleanup", "simplification"} }

func (r *PreferIoDiscard) DiagnosticMappings() []diagnostic.Mapping {
	return []diagnostic.Mapping{
		{DiagnosticID: "SA1019", Tool: diagnostic.Staticcheck, HasFix: true},
	}
}

func (r *PreferIoDiscard) Editor() recipe.TreeVisitor {
	return r.EditorWithData(newDiscardAcc())
}
func (r *PreferIoDiscard) EditorWithData(acc any) recipe.TreeVisitor {
	a := acc.(*discardAcc)
	return visitor.Init(&discardEditor{acc: a})
}

func (r *PreferIoDiscard) InitialValue(*recipe.ExecutionContext) any { return newDiscardAcc() }
func (r *PreferIoDiscard) Scanner(acc any) recipe.TreeVisitor {
	return visitor.Init(&discardScanner{acc: acc.(*discardAcc)})
}
