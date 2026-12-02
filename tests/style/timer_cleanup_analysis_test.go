/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package style_test

import (
	"github.com/moderneinc/recipes-go/recipes/style"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
	"github.com/stretchr/testify/require"
	"testing"
)

func timerUnit(t *testing.T, path, source string) *golang.CompilationUnit {
	t.Helper()
	cu, err := parser.NewGoParser().Parse(path, source)
	require.NoError(t, err)
	return cu
}
func timerRun(r recipe.Recipe, cu *golang.CompilationUnit) (*golang.CompilationUnit, []style.TimerCleanupRow) {
	ctx := recipe.NewExecutionContext()
	store := recipe.NewInMemoryDataTableStore()
	ctx.PutMessage(recipe.DataTableStoreKey, store)
	after := r.Editor().Visit(cu, ctx).(*golang.CompilationUnit)
	var rows []style.TimerCleanupRow
	for _, row := range store.GetRows(style.TimerCleanupTable.Descriptor().Name, "") {
		rows = append(rows, row.(style.TimerCleanupRow))
	}
	return after, rows
}
func TestTimerAuditReportsOwnershipWithoutEditing(t *testing.T) {
	cu := timerUnit(t, "main.go", `package main
import tm "time"
func local(){ t:=tm.NewTimer(tm.Second); <-t.C }
func returned() *tm.Ticker { t:=tm.NewTicker(tm.Second); return t }
func explicit(){ t:=tm.NewTicker(tm.Second); defer t.Stop(); <-t.C }
`)
	out, rows := timerRun(&style.AuditTimerCleanup{}, cu)
	require.Same(t, cu, out)
	require.Len(t, rows, 3)
	require.True(t, rows[0].Eligible)
	require.Empty(t, rows[0].Reason)
	require.False(t, rows[1].Eligible)
	require.Contains(t, rows[1].Reason, "escapes")
	require.False(t, rows[2].Eligible)
	require.Equal(t, "explicit Stop already manages this resource", rows[2].Reason)
}

type timerDamage struct {
	visitor.GoVisitor
	split bool
}

func (v *timerDamage) VisitIdentifier(id *java.Identifier, p any) java.J {
	if id.Name == "t" {
		if f, ok := v.Cursor().Parent().Value().(*java.FieldAccess); ok && f.Target == id {
			copy := *id
			if v.split {
				binding := *id.FieldType
				copy.FieldType = &binding
			} else {
				copy.FieldType = nil
			}
			return &copy
		}
	}
	return v.GoVisitor.VisitIdentifier(id, p)
}
func TestTimerCleanupRequiresSharedUseBindings(t *testing.T) {
	for _, split := range []bool{false, true} {
		cu := timerUnit(t, "main.go", `package main;import "time";func f(){t:=time.NewTicker(time.Second);<-t.C}`)
		damaged := visitor.Init(&timerDamage{split: split}).Visit(cu, nil).(*golang.CompilationUnit)
		out, rows := timerRun(&style.EnsureTickerStopped{}, damaged)
		require.Same(t, damaged, out)
		require.Len(t, rows, 1)
		require.False(t, rows[0].Eligible)
		require.Contains(t, rows[0].Reason, "reference")
	}
}
func TestTimerCleanupPreservesBindingsAndInput(t *testing.T) {
	source := "package main\nimport \"time\"\nfunc f(){\n t:=time.NewTimer(time.Second)\n <-t.C\n}\n"
	cu := timerUnit(t, "main.go", source)
	out, rows := timerRun(&style.EnsureTimerStopped{}, cu)
	require.True(t, rows[0].Eligible)
	require.Equal(t, source, printer.Print(cu))
	require.NotSame(t, cu, out)
	var binding *java.JavaTypeVariable
	visitor.Walk(out, func(n java.Tree) bool {
		if id, ok := n.(*java.Identifier); ok && id.Name == "t" {
			require.NotNil(t, id.FieldType)
			if binding == nil {
				binding = id.FieldType
			}
			require.Same(t, binding, id.FieldType)
		}
		return true
	})
	fresh := timerUnit(t, "main.go", printer.Print(out))
	again, rows := timerRun(&style.EnsureTimerStopped{}, fresh)
	require.Same(t, fresh, again)
	require.False(t, rows[0].Eligible)
}
func TestTimerCleanupVendorIsAuditOnly(t *testing.T) {
	cu := timerUnit(t, "vendor/example/f.go", `package example;import "time";func f(){t:=time.NewTimer(time.Second);<-t.C}`)
	out, rows := timerRun(&style.EnsureTimerStopped{}, cu)
	require.Same(t, cu, out)
	require.Equal(t, "vendored dependency", rows[0].Reason)
}
