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

type ReadDirMigrationRow struct {
	SourcePath      string
	CallExpression  string
	ResolvedCallee  bool
	ModuleGoVersion string
	CompatibleUses  int
	Eligible        bool
	HoldReason      string
}

var ReadDirMigrationTable = recipe.NewDataTable[ReadDirMigrationRow](
	"org.openrewrite.golang.codequality.AuditReadDirMigration$Findings", "ReadDir migration prerequisites", "Resolved ioutil.ReadDir calls and unattributed selectors on the known imported package, compiler-resolved result uses and eligibility for DirEntry migration. No source edits.",
	[]recipe.ColumnDescriptor{
		{Name: "sourcePath", DisplayName: "Source path", Description: "File containing the typed ioutil.ReadDir call.", Type: "String"},
		{Name: "callExpression", DisplayName: "Call expression", Description: "Source expression identifying the directory-read call; no resolved-target claim for unresolved selectors.", Type: "String"},
		{Name: "resolvedCallee", DisplayName: "Resolved callee", Description: "Whether the callee signature resolves to io/ioutil.ReadDir; argument attribution may be incomplete independently.", Type: "Boolean"},
		{Name: "moduleGoVersion", DisplayName: "Module Go version", Description: "Nearest loaded go.mod go directive, or empty if unavailable.", Type: "String"},
		{Name: "compatibleUses", DisplayName: "Compatible uses", Description: "Name, IsDir, range or len uses inspected before any hold was found.", Type: "Integer"},
		{Name: "eligible", DisplayName: "Eligible", Description: "Whether module version, error handling, result-use, import and attribution guards permit migration.", Type: "Boolean"},
		{Name: "holdReason", DisplayName: "Hold reason", Description: "Primary reason the call is preserved; empty when eligible. Module version is reported independently.", Type: "String"},
	})

type AuditReadDirMigration struct{ recipe.ScanningBase }

func (r *AuditReadDirMigration) Name() string {
	return "org.openrewrite.golang.codequality.AuditReadDirMigration"
}
func (r *AuditReadDirMigration) DisplayName() string { return "Audit directory-entry migration" }
func (r *AuditReadDirMigration) Description() string {
	return "Report resolved ioutil.ReadDir calls and unresolved selectors on the known imported package, nearest module Go version, DirEntry-compatible uses and reasons to preserve FileInfo or error-result behavior. Does not edit source or add markers. Unknown bindings and uses require review."
}
func (r *AuditReadDirMigration) Tags() []string { return []string{"analysis", "deprecation"} }
func (r *AuditReadDirMigration) DataTables() []recipe.DataTableDescriptor {
	return []recipe.DataTableDescriptor{ReadDirMigrationTable.Descriptor()}
}
func (r *AuditReadDirMigration) InitialValue(*recipe.ExecutionContext) any {
	return newGoModuleVersions()
}
func (r *AuditReadDirMigration) Scanner(acc any) recipe.TreeVisitor {
	return visitor.Init(&goModuleScanner{acc: acc.(*goModuleVersions)})
}
func (r *AuditReadDirMigration) EditorWithData(acc any) recipe.TreeVisitor {
	return visitor.Init(&auditReadDirVisitor{acc: acc.(*goModuleVersions)})
}

type auditReadDirVisitor struct {
	visitor.GoVisitor
	acc *goModuleVersions
}

func (v *auditReadDirVisitor) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	if ctx, ok := p.(*recipe.ExecutionContext); ok {
		for _, plan := range readDirPlans(cu, v.acc) {
			ReadDirMigrationTable.InsertRow(ctx, ReadDirMigrationRow{SourcePath: cu.SourcePath, CallExpression: strings.TrimSpace(printer.Print(plan.call)), ResolvedCallee: typedReadDir(plan.call), ModuleGoVersion: plan.version, CompatibleUses: plan.uses, Eligible: plan.reason == "", HoldReason: plan.reason})
		}
	}
	return cu
}
