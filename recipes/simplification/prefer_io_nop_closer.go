/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package simplification

import (
	"fmt"

	"github.com/moderneinc/recipes-go/diagnostic"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/template"
)

var ncR = template.Expr("ncR")

// PreferIoNopCloser replaces `ioutil.NopCloser(r)` with `io.NopCloser(r)` (Go 1.16+).
// Staticcheck: SA1019 (deprecated)
type PreferIoNopCloser struct {
	ioutilGo116Recipe
}

func (r *PreferIoNopCloser) Name() string {
	return "org.openrewrite.golang.codequality.PreferIoNopCloser"
}
func (r *PreferIoNopCloser) DisplayName() string {
	return "Prefer io.NopCloser"
}
func (r *PreferIoNopCloser) Description() string {
	return "Replace deprecated `ioutil.NopCloser(r)` with `io.NopCloser(r)` in modules declaring Go 1.16 or later. Preserve sources in older/unknown modules and vendor directories."
}
func (r *PreferIoNopCloser) Tags() []string { return []string{"cleanup", "simplification"} }

func (r *PreferIoNopCloser) DiagnosticMappings() []diagnostic.Mapping {
	return []diagnostic.Mapping{
		{DiagnosticID: "SA1019", Tool: diagnostic.Staticcheck, HasFix: true},
	}
}

func preferIoNopCloserImpl() recipe.Recipe {
	return template.NewRecipe(
		template.RecipeName("org.openrewrite.golang.codequality.PreferIoNopCloser$Impl"),
		template.WithDisplayName("ioutil.NopCloser → io.NopCloser"),
		template.WithBefore(fmt.Sprintf(`ioutil.NopCloser(%s)`, ncR), template.Imports("io/ioutil")),
		template.WithAfter(fmt.Sprintf(`io.NopCloser(%s)`, ncR), template.Imports("io"), template.SourceImports("io")),
		template.WithCaptures(ncR),
	)
}

func (r *PreferIoNopCloser) Editor() recipe.TreeVisitor {
	return r.EditorWithData(newGoModuleVersions())
}
func (r *PreferIoNopCloser) EditorWithData(acc any) recipe.TreeVisitor {
	return &ioutilVersionGate{versions: acc.(*goModuleVersions), delegate: preferIoNopCloserImpl().Editor()}
}
