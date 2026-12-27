/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package simplification

import (
	"github.com/moderneinc/recipes-go/diagnostic"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/template"
)

var (
	tfDir = template.Expr("tfDir")
	tfPat = template.Expr("tfPat")
)

// PreferOsCreateTemp replaces `ioutil.TempFile(dir, pattern)` with
// `os.CreateTemp(dir, pattern)` (Go 1.16+).
// Staticcheck: SA1019 (deprecated)
type PreferOsCreateTemp struct {
	ioutilGo116Recipe
}

func (r *PreferOsCreateTemp) Name() string {
	return "org.openrewrite.golang.codequality.PreferOsCreateTemp"
}
func (r *PreferOsCreateTemp) DisplayName() string {
	return "Prefer os.CreateTemp"
}
func (r *PreferOsCreateTemp) Description() string {
	return "Replace deprecated `ioutil.TempFile(dir, pattern)` with `os.CreateTemp(dir, pattern)` in modules declaring Go 1.16 or later. Preserve sources in older/unknown modules and vendor directories."
}
func (r *PreferOsCreateTemp) Tags() []string { return []string{"cleanup", "simplification"} }

func (r *PreferOsCreateTemp) DiagnosticMappings() []diagnostic.Mapping {
	return []diagnostic.Mapping{
		{DiagnosticID: "SA1019", Tool: diagnostic.Staticcheck, HasFix: true},
	}
}

func (r *PreferOsCreateTemp) Editor() recipe.TreeVisitor {
	return r.EditorWithData(newReadDirAcc())
}
func (r *PreferOsCreateTemp) EditorWithData(acc any) recipe.TreeVisitor {
	return newIoutilCallEditor(acc, "TempFile", "os", "CreateTemp", tfDir, tfPat)
}
