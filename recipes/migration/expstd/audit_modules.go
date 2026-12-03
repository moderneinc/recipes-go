/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package expstd

import (
	"path"

	"github.com/moderneinc/recipes-go/recipes/migration"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

type XExpModuleRow struct {
	SourcePath              string
	ModuleGoVersion         string
	ParsedSources           int
	UnparsedInputs          int
	RemovalHoldReason       string
	ImportingSources        int
	RemainingAfterMigration int
	DirectRequirement       bool
	RemoveNow               bool
	RemoveAfterMigration    bool
}

var XExpModuleTable = recipe.NewDataTable[XExpModuleRow](
	"org.openrewrite.golang.migration.XExpModuleReadiness", "x/exp module readiness", "Module ownership, source coverage and x/exp dependency decisions for loaded Go sources. Counts describe the supplied LSTs, not files unavailable to the run.",
	[]recipe.ColumnDescriptor{
		{Name: "sourcePath", DisplayName: "Source path", Description: "Module go.mod path.", Type: "String"},
		{Name: "moduleGoVersion", DisplayName: "Module Go version", Description: "Module go directive, empty when absent.", Type: "String"},
		{Name: "unparsedInputs", DisplayName: "Unparsed inputs", Description: "Known Go source or module parse failures belonging to this module.", Type: "Integer"},
		{Name: "removalHoldReason", DisplayName: "Removal hold reason", Description: "Why the composite preserves a direct requirement, including missing resolution or incomplete input coverage.", Type: "String"},
		{Name: "parsedSources", DisplayName: "Parsed sources", Description: "Loaded parsed sources owned by this module, excluding nested modules.", Type: "Integer"},
		{Name: "importingSources", DisplayName: "Importing sources", Description: "Owned sources currently importing any x/exp package.", Type: "Integer"},
		{Name: "remainingAfterMigration", DisplayName: "Remaining after migration", Description: "Owned sources still importing x/exp after the composite's planned edits.", Type: "Integer"},
		{Name: "directRequirement", DisplayName: "Direct requirement", Description: "Whether the module has a direct x/exp requirement.", Type: "Boolean"},
		{Name: "removeNow", DisplayName: "Remove now", Description: "Whether standalone cleanup can remove the direct requirement from the loaded sources.", Type: "Boolean"},
		{Name: "removeAfterMigration", DisplayName: "Remove after migration", Description: "Whether the composite can remove the direct requirement after its source edits.", Type: "Boolean"},
	})

// AuditXExpModules shares the composite's scan without editing source or go.mod.
type AuditXExpModules struct{ MigrateXExpToStdlib }

func (r *AuditXExpModules) Name() string        { return "org.openrewrite.golang.migration.AuditXExpModules" }
func (r *AuditXExpModules) DisplayName() string { return "Audit x/exp module migration readiness" }
func (r *AuditXExpModules) Description() string {
	return "Report each loaded module's Go version, owned parsed sources, remaining x/exp imports and dependency-cleanup decisions. Uses the composite migration's guards without editing files. Counts describe the supplied source trees; review source coverage before removing dependencies."
}
func (r *AuditXExpModules) Tags() []string { return []string{"analysis", "migration", "gomod"} }
func (r *AuditXExpModules) DataTables() []recipe.DataTableDescriptor {
	return []recipe.DataTableDescriptor{XExpModuleTable.Descriptor()}
}
func (r *AuditXExpModules) EditorWithData(acc any) recipe.TreeVisitor {
	return visitor.Init(&auditXExpModules{acc: acc.(*expUsageAcc)})
}

type auditXExpModules struct {
	visitor.GoVisitor
	acc *expUsageAcc
}

func (v *auditXExpModules) VisitGoMod(gm *golang.GoMod, p any) java.Tree {
	ctx, ok := p.(*recipe.ExecutionContext)
	if !ok {
		return gm
	}
	dir := path.Dir(moduleSourcePath(gm.SourcePath))
	row := XExpModuleRow{SourcePath: gm.SourcePath, ModuleGoVersion: v.acc.modules[dir], DirectRequirement: migration.RemoveRequire(gm, expModule) != gm}
	for _, source := range v.acc.sources {
		owner, _, found := v.acc.moduleFor(source.path)
		if !found || owner != dir {
			continue
		}
		row.ParsedSources++
		if source.imports {
			row.ImportingSources++
			if source.emptyFrom == "" || !v.acc.atLeast(source.path, source.emptyFrom) {
				row.RemainingAfterMigration++
			}
		}
	}
	row.RemoveNow = row.DirectRequirement && v.acc.removalHoldReason(gm, false) == ""
	row.RemoveAfterMigration = row.DirectRequirement && v.acc.removalHoldReason(gm, true) == ""
	if row.DirectRequirement {
		row.RemovalHoldReason = v.acc.removalHoldReason(gm, true)
	}
	for _, sourcePath := range v.acc.unparsed {
		owner, _, found := v.acc.moduleFor(sourcePath)
		if found && owner == dir {
			row.UnparsedInputs++
		}
	}
	XExpModuleTable.InsertRow(ctx, row)
	return gm
}
