/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package redundancy

import (
	"github.com/moderneinc/recipes-go/diagnostic"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// UseDocumentedBlankImport finds blank imports (`import _ "pkg"`). Blank imports are
// used for side effects and should be documented with a comment explaining
// why the side-effect import is needed.
type UseDocumentedBlankImport struct {
	recipe.Base
}

func (r *UseDocumentedBlankImport) Name() string {
	return "org.openrewrite.golang.codequality.UseDocumentedBlankImport"
}
func (r *UseDocumentedBlankImport) DisplayName() string { return "Use documented blank imports" }
func (r *UseDocumentedBlankImport) Description() string {
	return "Find blank imports (`import _ \"pkg\"`). Blank imports are used for side effects and should be documented."
}
func (r *UseDocumentedBlankImport) Tags() []string { return []string{"cleanup", "redundancy"} }

func (r *UseDocumentedBlankImport) DiagnosticMappings() []diagnostic.Mapping {
	return []diagnostic.Mapping{
		{DiagnosticID: "blank-imports", Tool: diagnostic.GolangciLint, HasFix: true},
	}
}

func (r *UseDocumentedBlankImport) Editor() recipe.TreeVisitor {
	return visitor.Init(&useDocumentedBlankImportVisitor{})
}

type useDocumentedBlankImportVisitor struct {
	visitor.GoVisitor
}

func (v *useDocumentedBlankImportVisitor) VisitImport(imp *java.Import, p any) java.J {
	imp = v.GoVisitor.VisitImport(imp, p).(*java.Import)

	if imp.Alias == nil {
		return imp
	}

	aliasIdent := imp.Alias.Element
	if aliasIdent.Name != "_" {
		return imp
	}

	return imp.WithMarkers(
		java.MarkupInfo(imp.Markers, "This package is imported only for its side effects. A comment should say why it is needed."),
	)
}
