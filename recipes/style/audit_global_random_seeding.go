/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style

import (
	"strings"

	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

type GlobalRandomSeedingRow struct {
	SourcePath      string
	ModuleGoVersion string
	SeedExpression  string
	Standalone      bool
	Test            bool
	Vendored        bool
	Eligible        bool
	HoldReason      string
}

var GlobalRandomSeedingTable = recipe.NewDataTable[GlobalRandomSeedingRow](
	"org.openrewrite.golang.codequality.AuditGlobalRandomSeeding$Findings",
	"Global random seeding", "Typed math/rand.Seed calls and prerequisites for clock-seed removal. No security or exposure claim.",
	[]recipe.ColumnDescriptor{
		{Name: "sourcePath", DisplayName: "Source path", Description: "File containing the typed global Seed call.", Type: "String"},
		{Name: "moduleGoVersion", DisplayName: "Module Go version", Description: "Nearest loaded go.mod go directive, or empty if unavailable.", Type: "String"},
		{Name: "seedExpression", DisplayName: "Seed expression", Description: "Recognized clock seed or deliberate/unknown expression requiring preservation.", Type: "String"},
		{Name: "standalone", DisplayName: "Standalone", Description: "Whether the call is directly in a statement list.", Type: "Boolean"},
		{Name: "test", DisplayName: "Test", Description: "Whether the source is a Go test file.", Type: "Boolean"},
		{Name: "vendored", DisplayName: "Vendored", Description: "Whether the source is under vendor.", Type: "Boolean"},
		{Name: "eligible", DisplayName: "Eligible", Description: "Whether removal meets the source-visible guards under default runtime configuration.", Type: "Boolean"},
		{Name: "holdReason", DisplayName: "Hold reason", Description: "Reason to preserve the call; empty for eligible clock seeds. External environment/workspace overrides are not proven.", Type: "String"},
	})

// AuditGlobalRandomSeeding reports without changing source or adding markers.
type AuditGlobalRandomSeeding struct{ recipe.ScanningBase }

func (r *AuditGlobalRandomSeeding) Name() string {
	return "org.openrewrite.golang.codequality.AuditGlobalRandomSeeding"
}
func (r *AuditGlobalRandomSeeding) DisplayName() string { return "Audit global random seeding" }
func (r *AuditGlobalRandomSeeding) Description() string {
	return "Report typed math/rand.Seed calls, owning module Go version, seed kind, statement position, and clock-seed removal eligibility. Hold deliberate seeds and argument evaluation, pre-1.20 or unknown module versions, vendored code, and visible compatibility overrides. External GODEBUG and workspace settings require separate review. Does not classify math/rand as suitable for cryptographic use."
}
func (r *AuditGlobalRandomSeeding) Tags() []string { return []string{"analysis", "deprecation"} }
func (r *AuditGlobalRandomSeeding) DataTables() []recipe.DataTableDescriptor {
	return []recipe.DataTableDescriptor{GlobalRandomSeedingTable.Descriptor()}
}
func (r *AuditGlobalRandomSeeding) InitialValue(*recipe.ExecutionContext) any { return newSeedAcc() }
func (r *AuditGlobalRandomSeeding) Scanner(acc any) recipe.TreeVisitor        { return seedScanner(acc) }
func (r *AuditGlobalRandomSeeding) EditorWithData(acc any) recipe.TreeVisitor {
	return visitor.Init(&auditGlobalSeedVisitor{acc: acc.(*seedAcc)})
}

type auditGlobalSeedVisitor struct {
	visitor.GoVisitor
	acc        *seedAcc
	sourcePath string
}

func (v *auditGlobalSeedVisitor) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	v.sourcePath = cu.SourcePath
	return v.GoVisitor.VisitCompilationUnit(cu, p)
}
func (v *auditGlobalSeedVisitor) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	mi = v.GoVisitor.VisitMethodInvocation(mi, p).(*java.MethodInvocation)
	if typedSeedMatch(globalSeedMatcher, mi) {
		if ctx, ok := p.(*recipe.ExecutionContext); ok {
			version, kind, reason := seedDecision(v.acc, v.sourcePath, mi, v.Cursor())
			GlobalRandomSeedingTable.InsertRow(ctx, GlobalRandomSeedingRow{SourcePath: v.sourcePath, ModuleGoVersion: version, SeedExpression: kind, Standalone: seedStatement(v.Cursor(), mi), Test: strings.HasSuffix(v.sourcePath, "_test.go"), Vendored: seedVendored(v.sourcePath), Eligible: reason == "", HoldReason: reason})
		}
	}
	return mi
}
