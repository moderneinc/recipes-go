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

var rfName = template.Expr("rfName")

// PreferOsReadFile replaces `ioutil.ReadFile(name)` with `os.ReadFile(name)` (Go 1.16+).
// Staticcheck: SA1019 (deprecated)
type PreferOsReadFile struct {
	ioutilGo116Recipe
}

func (r *PreferOsReadFile) Name() string {
	return "org.openrewrite.golang.codequality.PreferOsReadFile"
}
func (r *PreferOsReadFile) DisplayName() string {
	return "Prefer os.ReadFile"
}
func (r *PreferOsReadFile) Description() string {
	return "Replace deprecated `ioutil.ReadFile(name)` with `os.ReadFile(name)` in modules declaring Go 1.16 or later. Preserve sources in older/unknown modules and vendor directories."
}
func (r *PreferOsReadFile) Tags() []string { return []string{"cleanup", "simplification"} }

func (r *PreferOsReadFile) DiagnosticMappings() []diagnostic.Mapping {
	return []diagnostic.Mapping{
		{DiagnosticID: "SA1019", Tool: diagnostic.Staticcheck, HasFix: true},
	}
}

func preferOsReadFileImpl() recipe.Recipe {
	return template.NewRecipe(
		template.RecipeName("org.openrewrite.golang.codequality.PreferOsReadFile$Impl"),
		template.WithDisplayName("ioutil.ReadFile → os.ReadFile"),
		template.WithBefore(fmt.Sprintf(`ioutil.ReadFile(%s)`, rfName), template.Imports("io/ioutil")),
		template.WithAfter(fmt.Sprintf(`os.ReadFile(%s)`, rfName), template.Imports("os"), template.SourceImports("os")),
		template.WithCaptures(rfName),
	)
}

func (r *PreferOsReadFile) Editor() recipe.TreeVisitor {
	return r.EditorWithData(newGoModuleVersions())
}
func (r *PreferOsReadFile) EditorWithData(acc any) recipe.TreeVisitor {
	return &ioutilVersionGate{versions: acc.(*goModuleVersions), delegate: preferOsReadFileImpl().Editor()}
}
