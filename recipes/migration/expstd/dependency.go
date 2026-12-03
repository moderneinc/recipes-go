/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package expstd

import (
	"path"
	"strings"

	"github.com/moderneinc/recipes-go/recipes/migration"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// RemoveXExpDependency removes direct requirements unused by the loaded module sources.
type RemoveXExpDependency struct {
	recipe.ScanningBase
}

func (r *RemoveXExpDependency) Name() string {
	return "org.openrewrite.golang.migration.RemoveXExpDependency"
}
func (r *RemoveXExpDependency) DisplayName() string {
	return "Remove the `golang.org/x/exp` requirement once unused"
}
func (r *RemoveXExpDependency) Description() string {
	return "Drop a direct `require golang.org/x/exp` directive only when the owning module has parsed Go sources and none still imports x/exp. Sources in nested or sibling modules are considered separately. Preserve indirect requirements, known unparsed Go inputs, and modules without trusted resolution excluding x/exp from the build list. This retains version floors still needed transitively. Does not migrate source or edit go.sum; run `go mod tidy` afterwards."
}
func (r *RemoveXExpDependency) Tags() []string {
	return []string{"migration", "stdlib", "gomod"}
}

func (r *RemoveXExpDependency) InitialValue(*recipe.ExecutionContext) any {
	return newExpUsageAcc()
}
func (r *RemoveXExpDependency) Scanner(acc any) recipe.TreeVisitor {
	return visitor.Init(&expUsageScanner{acc: acc.(*expUsageAcc)})
}
func (r *RemoveXExpDependency) EditorWithData(acc any) recipe.TreeVisitor {
	return visitor.Init(&removeExpRequireEditor{acc: acc.(*expUsageAcc)})
}

// Keep source ownership until all go.mod files have been scanned, regardless of scan order.
type expUsageAcc struct {
	moduleAcc
	sources  []expSourceUsage
	unparsed []string
}

func newExpUsageAcc() *expUsageAcc {
	return &expUsageAcc{moduleAcc: *newModuleAcc()}
}

type expSourceUsage struct {
	path      string
	imports   bool
	emptyFrom string
}

type expUsageScanner struct {
	visitor.GoVisitor
	acc            *expUsageAcc
	migrateSources bool
}

func (v *expUsageScanner) PreVisit(t java.Tree, p any) java.Tree {
	if failed, ok := t.(*java.ParseError); ok {
		name := moduleSourcePath(failed.SourcePath)
		if strings.HasSuffix(name, ".go") || path.Base(name) == "go.mod" {
			v.acc.unparsed = append(v.acc.unparsed, name)
		}
		v.acc.recordUnparsedModule(failed)
	}
	return t
}

func (v *expUsageScanner) VisitGoMod(gm *golang.GoMod, p any) java.Tree {
	v.acc.addModule(gm)
	return gm
}
func (v *expUsageScanner) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	usage := expSourceUsage{path: moduleSourcePath(cu.SourcePath), imports: importsXExp(cu)}
	if usage.imports && v.migrateSources {
		for _, goVersion := range []string{go121, go123} {
			gate := &moduleAcc{modules: map[string]string{path.Dir(usage.path): goVersion}}
			if !importsXExp(applyXExpMigrations(cu, gate)) {
				usage.emptyFrom = goVersion
				break
			}
		}
	}
	v.acc.sources = append(v.acc.sources, usage)
	return cu
}

type removeExpRequireEditor struct {
	visitor.GoVisitor
	acc *expUsageAcc
}

func (v *removeExpRequireEditor) VisitGoMod(gm *golang.GoMod, p any) java.Tree {
	if v.acc.removalHoldReason(gm, false) != "" {
		return gm
	}
	return migration.RemoveRequire(gm, expModule)
}

// A pruned module graph cannot prove that a selected dependency is disposable.
// Keep its version floor unless trusted resolution already excludes it.
func (a *expUsageAcc) removalHoldReason(gm *golang.GoMod, migrateSources bool) string {
	for _, sourcePath := range a.unparsed {
		owner, _, found := a.moduleFor(sourcePath)
		if found && owner == path.Dir(moduleSourcePath(gm.SourcePath)) {
			return "module has unparsed Go inputs"
		}
	}
	if !a.unusedInModule(gm.SourcePath, migrateSources) {
		return "no parsed source evidence or remaining x/exp imports"
	}
	resolved := java.FindMarker[golang.GoResolutionResult](gm.Markers)
	if resolved == nil || resolved.ResolutionStatus != golang.GoResolutionResolved || len(resolved.ResolvedDependencies) == 0 {
		return "trusted module build list is unavailable"
	}
	if resolved.FindResolved(expModule) != nil {
		return "x/exp remains in the selected module build list"
	}
	return ""
}

// Only the composite may account for source changes it performs in this execution.
func (a *expUsageAcc) unusedInModule(goModPath string, migrateSources bool) bool {
	dir := path.Dir(moduleSourcePath(goModPath))
	ownedSources := 0
	for _, source := range a.sources {
		owner, _, found := a.moduleFor(source.path)
		if !found || owner != dir {
			continue
		}
		ownedSources++
		if source.imports {
			if !migrateSources || source.emptyFrom == "" || !a.atLeast(source.path, source.emptyFrom) {
				return false
			}
		}
	}
	return ownedSources > 0
}

// applyXExpMigrations runs the package migrations over cu in turn,
// draining the imports each queues so the next one sees them.
func applyXExpMigrations(cu *golang.CompilationUnit, acc *moduleAcc) *golang.CompilationUnit {
	editors := []recipe.TreeVisitor{
		(&MigrateXExpSlicesToStdlib{}).EditorWithData(acc),
		(&MigrateXExpMapsToStdlib{}).EditorWithData(acc),
		(&MigrateXExpConstraintsToStdlib{}).EditorWithData(acc),
		(&MigrateXExpSlogToStdlib{}).EditorWithData(acc),
	}
	ctx := recipe.NewExecutionContext()
	current := cu
	for _, editor := range editors {
		if migrated, ok := visitor.DrainAfterVisits(editor, editor.Visit(current, ctx), ctx).(*golang.CompilationUnit); ok {
			current = migrated
		}
	}
	return current
}

// importsXExp reports whether cu imports anything under golang.org/x/exp.
func importsXExp(cu *golang.CompilationUnit) bool {
	if cu == nil || cu.Imports == nil {
		return false
	}
	for _, rp := range cu.Imports.Elements {
		if path := rp.Element.Path(); path == expModule || strings.HasPrefix(path, expModule+"/") {
			return true
		}
	}
	return false
}
