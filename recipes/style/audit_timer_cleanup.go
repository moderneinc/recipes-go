/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package style

import (
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

type AuditTimerCleanup struct{ recipe.Base }

func (r *AuditTimerCleanup) Name() string {
	return "org.openrewrite.golang.codequality.AuditTimerCleanup"
}
func (r *AuditTimerCleanup) DisplayName() string { return "Audit timer and ticker cleanup ownership" }
func (r *AuditTimerCleanup) Description() string {
	return "Report time.NewTimer and time.NewTicker sites and the compiler-binding, escape, existing-cleanup and loop checks used by EnsureTimerStopped and EnsureTickerStopped. Leaves source unchanged. Holds are not confirmed leaks: an escaped resource may be managed by its receiving owner, and Go 1.23 can collect unreachable timers and tickers without Stop."
}
func (r *AuditTimerCleanup) Tags() []string { return []string{"analysis", "resource-management"} }
func (r *AuditTimerCleanup) DataTables() []recipe.DataTableDescriptor {
	return []recipe.DataTableDescriptor{TimerCleanupTable.Descriptor()}
}
func (r *AuditTimerCleanup) Editor() recipe.TreeVisitor {
	return visitor.Init(&timerCleanupVisitor{audit: true})
}
