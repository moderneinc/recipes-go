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
	wfName = template.Expr("wfName")
	wfData = template.Expr("wfData")
	wfPerm = template.Expr("wfPerm")
)

// PreferOsWriteFile replaces `ioutil.WriteFile(name, data, perm)` with
// `os.WriteFile(name, data, perm)` (Go 1.16+).
// Staticcheck: SA1019 (deprecated)
type PreferOsWriteFile struct {
	ioutilGo116Recipe
}

func (r *PreferOsWriteFile) Name() string {
	return "org.openrewrite.golang.codequality.PreferOsWriteFile"
}
func (r *PreferOsWriteFile) DisplayName() string {
	return "Prefer os.WriteFile"
}
func (r *PreferOsWriteFile) Description() string {
	return "Replace deprecated `ioutil.WriteFile(name, data, perm)` with `os.WriteFile(name, data, perm)` in modules declaring Go 1.16 or later. Preserve sources in older/unknown modules and vendor directories."
}
func (r *PreferOsWriteFile) Tags() []string { return []string{"cleanup", "simplification"} }

func (r *PreferOsWriteFile) DiagnosticMappings() []diagnostic.Mapping {
	return []diagnostic.Mapping{
		{DiagnosticID: "SA1019", Tool: diagnostic.Staticcheck, HasFix: true},
	}
}

func (r *PreferOsWriteFile) Editor() recipe.TreeVisitor {
	return r.EditorWithData(newReadDirAcc())
}
func (r *PreferOsWriteFile) EditorWithData(acc any) recipe.TreeVisitor {
	return newIoutilCallEditor(acc, "WriteFile", "os", "WriteFile", wfName, wfData, wfPerm)
}
