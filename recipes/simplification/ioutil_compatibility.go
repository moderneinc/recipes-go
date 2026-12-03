/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package simplification

import (
	"strings"

	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// A host toolchain does not establish the minimum supported consumer Go version.
// Scan each supplied go.mod and let the nearest module govern its source files.
type ioutilGo116Recipe struct{ recipe.ScanningBase }

func (ioutilGo116Recipe) InitialValue(*recipe.ExecutionContext) any { return newGoModuleVersions() }
func (ioutilGo116Recipe) Scanner(acc any) recipe.TreeVisitor {
	return visitor.Init(&goModuleScanner{acc: acc.(*goModuleVersions)})
}

type ioutilVersionGate struct {
	versions *goModuleVersions
	delegate recipe.TreeVisitor
}

func (v *ioutilVersionGate) Visit(t java.Tree, p any) java.Tree {
	cu, ok := t.(*golang.CompilationUnit)
	if !ok {
		return t
	}
	if _, reason := v.versions.version(cu.SourcePath); reason != "" {
		return t
	}
	for _, part := range strings.Split(strings.ReplaceAll(cu.SourcePath, "\\", "/"), "/") {
		if part == "vendor" {
			return t
		}
	}
	next := v.delegate.Visit(t, p)
	// The delegate owns its import/format follow-up visitors. Drain that queue
	// here so both native and RPC execution see the complete transformation.
	return visitor.DrainAfterVisits(v.delegate, next, p)
}
