/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package simplification

import (
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
	"strings"
)

type DiscardMigrationRow struct {
	SourcePath          string
	ReferenceExpression string
	Package             string
	ResolvedBinding     bool
	ReferenceKind       string
	ModuleGoVersion     string
	Eligible            bool
	HoldReason          string
	BlockingSourcePath  string
	BlockingExpression  string
}

var DiscardMigrationTable = recipe.NewDataTable[DiscardMigrationRow](
	"org.openrewrite.golang.codequality.AuditDiscardMigration$Findings", "Discard migration prerequisites", "References to io.Discard and ioutil.Discard in supplied sources, including assignments and address observations that prevent migration throughout the repository. Unresolved candidates are reported without claiming a resolved symbol. External dependencies not supplied to the scan are outside its proof.",
	[]recipe.ColumnDescriptor{
		{Name: "sourcePath", DisplayName: "Source path", Description: "File containing the reference.", Type: "String"},
		{Name: "referenceExpression", DisplayName: "Reference expression", Description: "The source expression naming Discard.", Type: "String"},
		{Name: "package", DisplayName: "Package", Description: "Resolved package or imported candidate package when the binding is unresolved.", Type: "String"},
		{Name: "resolvedBinding", DisplayName: "Resolved binding", Description: "Whether the compiler variable binding names io.Discard or io/ioutil.Discard.", Type: "Boolean"},
		{Name: "referenceKind", DisplayName: "Reference kind", Description: "Read, write, address observation, or unresolved candidate; taking a variable address blocks migration even without a visible write.", Type: "String"},
		{Name: "moduleGoVersion", DisplayName: "Module Go version", Description: "Nearest supplied go.mod go directive, or empty when unavailable.", Type: "String"},
		{Name: "eligible", DisplayName: "Eligible", Description: "Whether this legacy reference passes the version, repository mutation, binding and import guards for migration.", Type: "Boolean"},
		{Name: "holdReason", DisplayName: "Hold reason", Description: "Reason to preserve the reference; empty when eligible. Modern io.Discard references are already migrated.", Type: "String"},
		{Name: "blockingSourcePath", DisplayName: "Blocking source path", Description: "Deterministically selected file containing the repository-wide mutation or binding hazard, when relevant.", Type: "String"},
		{Name: "blockingExpression", DisplayName: "Blocking expression", Description: "Discard expression causing the repository-wide hold, when relevant.", Type: "String"},
	})

type AuditDiscardMigration struct{ recipe.ScanningBase }

func (r *AuditDiscardMigration) Name() string {
	return "org.openrewrite.golang.codequality.AuditDiscardMigration"
}
func (r *AuditDiscardMigration) DisplayName() string { return "Audit Discard migration" }
func (r *AuditDiscardMigration) Description() string {
	return "Report io.Discard and ioutil.Discard references, module versions and cross-file assignment, address and attribution hazards. Test and vendor sources participate in the scan; vendor references are never migration candidates. Does not edit source or add markers. Unprovided dependencies are outside the scan."
}
func (r *AuditDiscardMigration) Tags() []string { return []string{"analysis", "deprecation"} }
func (r *AuditDiscardMigration) DataTables() []recipe.DataTableDescriptor {
	return []recipe.DataTableDescriptor{DiscardMigrationTable.Descriptor()}
}
func (r *AuditDiscardMigration) InitialValue(*recipe.ExecutionContext) any { return newDiscardAcc() }
func (r *AuditDiscardMigration) Scanner(acc any) recipe.TreeVisitor {
	return visitor.Init(&discardScanner{acc: acc.(*discardAcc)})
}
func (r *AuditDiscardMigration) EditorWithData(acc any) recipe.TreeVisitor {
	return visitor.Init(&auditDiscardVisitor{acc: acc.(*discardAcc)})
}

type auditDiscardVisitor struct {
	visitor.GoVisitor
	acc *discardAcc
}

func (v *auditDiscardVisitor) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	if ctx, ok := p.(*recipe.ExecutionContext); ok {
		refs := discardReferences(cu)
		if len(refs) == 0 {
			return cu
		}
		_, _, importReason := discardQualifier(cu, v.acc)
		for _, ref := range refs {
			version, reason, hazard := v.acc.decision(cu, ref, importReason)
			DiscardMigrationTable.InsertRow(ctx, DiscardMigrationRow{SourcePath: cu.SourcePath, ReferenceExpression: strings.TrimSpace(printer.Print(ref.expr)), Package: ref.pkg, ResolvedBinding: ref.resolved, ReferenceKind: ref.kind, ModuleGoVersion: version, Eligible: reason == "", HoldReason: reason, BlockingSourcePath: hazard.source, BlockingExpression: hazard.expression})
		}
	}
	return cu
}
