/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package simplification

import (
	"github.com/moderneinc/recipes-go/diagnostic"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/template"
)

var raR = template.Expr("raR")

// PreferIoReadAll replaces `ioutil.ReadAll(r)` with `io.ReadAll(r)` (Go 1.16+).
// Staticcheck: SA1019 (deprecated)
type PreferIoReadAll struct {
	ioutilGo116Recipe
}

func (r *PreferIoReadAll) Name() string {
	return "org.openrewrite.golang.codequality.PreferIoReadAll"
}
func (r *PreferIoReadAll) DisplayName() string {
	return "Prefer io.ReadAll"
}
func (r *PreferIoReadAll) Description() string {
	return "Replace deprecated `ioutil.ReadAll(r)` with `io.ReadAll(r)` in modules declaring Go 1.16 or later. Preserve sources in older/unknown modules and vendor directories."
}
func (r *PreferIoReadAll) Tags() []string { return []string{"cleanup", "simplification"} }

func (r *PreferIoReadAll) DiagnosticMappings() []diagnostic.Mapping {
	return []diagnostic.Mapping{
		{DiagnosticID: "SA1019", Tool: diagnostic.Staticcheck, HasFix: true},
	}
}

func (r *PreferIoReadAll) Editor() recipe.TreeVisitor {
	return r.EditorWithData(newReadDirAcc())
}
func (r *PreferIoReadAll) EditorWithData(acc any) recipe.TreeVisitor {
	return newIoutilCallEditor(acc, "ReadAll", "io", "ReadAll", raR)
}
