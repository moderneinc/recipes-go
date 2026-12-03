/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package simplification

import (
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

type MinMaxMigrationRow struct {
	SourcePath      string
	CallExpression  string
	ModuleGoVersion string
	Eligible        bool
	HoldReason      string
}

var MinMaxMigrationTable = recipe.NewDataTable[MinMaxMigrationRow](
	"org.openrewrite.golang.codequality.MinMaxMigrationDecisions", "Min/max migration decisions", "Typed math.Min and math.Max calls and prerequisites for equivalent Go builtins. Unknown floating-point values and constant-only results require review.",
	[]recipe.ColumnDescriptor{
		{Name: "sourcePath", DisplayName: "Source path", Description: "File containing the typed call.", Type: "String"},
		{Name: "callExpression", DisplayName: "Call expression", Description: "Original math.Min or math.Max expression.", Type: "String"},
		{Name: "moduleGoVersion", DisplayName: "Module Go version", Description: "Nearest loaded go.mod go directive, or empty when unavailable.", Type: "String"},
		{Name: "eligible", DisplayName: "Eligible", Description: "Whether version, binding, floating-point and constant-result guards permit migration.", Type: "Boolean"},
		{Name: "holdReason", DisplayName: "Hold reason", Description: "Primary reason to preserve the call; empty when eligible.", Type: "String"},
	})

// AuditMinMaxMigration uses the transformation's prerequisites without editing source.
type AuditMinMaxMigration struct{ PreferMinMaxBuiltin }

func (r *AuditMinMaxMigration) Name() string {
	return "org.openrewrite.golang.codequality.AuditMinMaxMigration"
}
func (r *AuditMinMaxMigration) DisplayName() string { return "Audit min/max builtin migration" }
func (r *AuditMinMaxMigration) Description() string {
	return "Report typed math.Min and math.Max calls, module Go versions and the prerequisites for an equivalent builtin call. Does not edit source or add markers."
}
func (r *AuditMinMaxMigration) Tags() []string { return []string{"analysis", "simplification"} }
func (r *AuditMinMaxMigration) Editor() recipe.TreeVisitor {
	return r.EditorWithData(r.InitialValue(nil))
}
func (r *AuditMinMaxMigration) EditorWithData(acc any) recipe.TreeVisitor {
	return visitor.Init(&minMaxVisitor{state: acc.(*slicesSortState), audit: true})
}
