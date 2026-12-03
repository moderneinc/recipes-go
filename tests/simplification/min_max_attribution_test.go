/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package simplification_test

import (
	"github.com/moderneinc/recipes-go/recipes/simplification"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
	"github.com/stretchr/testify/require"
	"testing"
)

func minMaxApply(t *testing.T, r recipe.ScanningRecipe, cu *golang.CompilationUnit, siblings ...*golang.CompilationUnit) (*golang.CompilationUnit, []simplification.MinMaxMigrationRow) {
	t.Helper()
	ctx := recipe.NewExecutionContext()
	store := recipe.NewInMemoryDataTableStore()
	ctx.PutMessage(recipe.DataTableStoreKey, store)
	gm, err := parser.ParseGoModFile("go.mod", "module example.com/app\n\ngo 1.21\n")
	require.NoError(t, err)
	acc := r.InitialValue(ctx)
	sc := r.Scanner(acc)
	sc.Visit(gm, ctx)
	sc.Visit(cu, ctx)
	for _, s := range siblings {
		sc.Visit(s, ctx)
	}
	v := r.EditorWithData(acc)
	next := visitor.DrainAfterVisits(v, v.Visit(cu, ctx), ctx).(*golang.CompilationUnit)
	rows := []simplification.MinMaxMigrationRow{}
	for _, row := range store.GetRows(simplification.MinMaxMigrationTable.Descriptor().Name, "") {
		rows = append(rows, row.(simplification.MinMaxMigrationRow))
	}
	return next, rows
}
func TestMinMaxAuditAndFreshTypes(t *testing.T) {
	source := readDirSource(t, `package p;import "math";func f(x float64) float64{return math.Min(math.Max(x,0),2)}`)
	cu, err := parser.NewGoParser().Parse("main.go", source)
	require.NoError(t, err)
	audit, rows := minMaxApply(t, &simplification.AuditMinMaxMigration{}, cu)
	require.Same(t, cu, audit)
	require.Len(t, rows, 2)
	for _, row := range rows {
		require.True(t, row.Eligible, row.HoldReason)
	}
	after, actualRows := minMaxApply(t, &simplification.PreferMinMaxBuiltin{}, cu)
	require.Equal(t, rows, actualRows)
	fresh, err := parser.NewGoParser().Parse("main.go", printer.Print(after))
	require.NoError(t, err)
	require.Equal(t, readDirTypes(fresh), readDirTypes(after))
	require.Equal(t, source, printer.Print(cu))
	again, _ := minMaxApply(t, &simplification.PreferMinMaxBuiltin{}, after)
	require.Equal(t, printer.Print(after), printer.Print(again))
	again, _ = minMaxApply(t, &simplification.PreferMinMaxBuiltin{}, fresh)
	require.Equal(t, printer.Print(after), printer.Print(again))
}
func TestMinMaxSiblingPackageShadow(t *testing.T) {
	cu, err := parser.NewGoParser().Parse("main.go", `package p;import "math";func f(x float64)float64{return math.Min(x,2)}`)
	require.NoError(t, err)
	sibling, err := parser.NewGoParser().Parse("other.go", `package p;func min(a,b float64)float64{return 99}`)
	require.NoError(t, err)
	next, rows := minMaxApply(t, &simplification.PreferMinMaxBuiltin{}, cu, sibling)
	require.Same(t, cu, next)
	require.Len(t, rows, 1)
	require.Equal(t, "builtin name occurs in the file or package", rows[0].HoldReason)
}
