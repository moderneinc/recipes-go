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
	return "Drop a direct `require golang.org/x/exp` directive only when the owning module has parsed Go sources and none still imports x/exp. Sources in nested or sibling modules are considered separately. Preserve indirect requirements and modules with no parsed source evidence. Does not migrate source or edit go.sum; run `go mod tidy` afterwards."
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
	sources []expSourceUsage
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
	if !v.acc.unusedInModule(gm.SourcePath, false) {
		return gm
	}
	return migration.RemoveRequire(gm, expModule)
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
