/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style

import (
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// EnsureTimerStopped finds calls to `time.NewTimer` and inserts
// `defer timer.Stop()` after the assignment.
type EnsureTimerStopped struct {
	recipe.Base
}

func (r *EnsureTimerStopped) Name() string {
	return "org.openrewrite.golang.codequality.EnsureTimerStopped"
}
func (r *EnsureTimerStopped) DisplayName() string { return "Ensure timer stopped" }
func (r *EnsureTimerStopped) Description() string {
	return "Add a deferred Stop to a fresh function-local time.NewTimer result when compiler bindings show that the resource and its channel do not escape. Keep returned, stored, aliased, captured, reassigned, asynchronously used or already stopped resources unchanged, and report decisions. Acquisitions in loops and incomplete bindings require review. Since Go 1.23 unreachable timers and tickers can be garbage collected without Stop; this recipe concerns explicit local lifetime, not a claim that every unstopped resource leaks a goroutine."
}
func (r *EnsureTimerStopped) Tags() []string { return []string{"style", "resource-management"} }

func (r *EnsureTimerStopped) DataTables() []recipe.DataTableDescriptor {
	return []recipe.DataTableDescriptor{TimerCleanupTable.Descriptor()}
}
func (r *EnsureTimerStopped) Editor() recipe.TreeVisitor {
	return visitor.Init(&timerCleanupVisitor{kind: "Timer"})
}
