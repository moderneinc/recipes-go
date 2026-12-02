/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package simplification_test

import (
	"fmt"
	"testing"

	"github.com/moderneinc/recipes-go/recipes/simplification"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
	"github.com/stretchr/testify/require"
)

func discardUnit(t *testing.T, path, source string) *golang.CompilationUnit {
	t.Helper()
	cu, err := parser.NewGoParser().Parse(path, readDirSource(t, source))
	require.NoError(t, err)
	return cu
}
func discardRun(t *testing.T, r recipe.ScanningRecipe, files ...*golang.CompilationUnit) ([]java.Tree, *recipe.ExecutionContext) {
	t.Helper()
	ctx := recipe.NewExecutionContext()
	ctx.PutMessage(recipe.DataTableStoreKey, recipe.NewInMemoryDataTableStore())
	gm, err := parser.ParseGoModFile("go.mod", "module example.com/app\n\ngo 1.16\n")
	require.NoError(t, err)
	acc := r.InitialValue(ctx)
	sc := r.Scanner(acc)
	require.Same(t, gm, sc.Visit(gm, ctx))
	for _, cu := range files {
		require.Same(t, cu, sc.Visit(cu, ctx))
	}
	editor := r.EditorWithData(acc)
	var out []java.Tree
	for _, cu := range files {
		next := editor.Visit(cu, ctx)
		out = append(out, visitor.DrainAfterVisits(editor, next, ctx))
	}
	return out, ctx
}
func discardRows(ctx *recipe.ExecutionContext) []simplification.DiscardMigrationRow {
	value, _ := ctx.GetMessage(recipe.DataTableStoreKey)
	var rows []simplification.DiscardMigrationRow
	for _, row := range value.(recipe.DataTableStore).GetRows(simplification.DiscardMigrationTable.Descriptor().Name, "") {
		rows = append(rows, row.(simplification.DiscardMigrationRow))
	}
	return rows
}
func TestAuditDiscardCrossFileDecisionsAndIdentity(t *testing.T) {
	read := discardUnit(t, "read.go", `package main;import old "io/ioutil";var sink=old.Discard`)
	write := discardUnit(t, "write.go", `package main;import "io";func f(w io.Writer){io.Discard=w}`)
	after, ctx := discardRun(t, &simplification.AuditDiscardMigration{}, read, write)
	require.Same(t, read, after[0])
	require.Same(t, write, after[1])
	rows := discardRows(ctx)
	require.Len(t, rows, 2)
	for _, row := range rows {
		require.False(t, row.Eligible)
		require.Equal(t, "write.go", row.BlockingSourcePath)
		require.Equal(t, "Discard variable is assigned", row.HoldReason)
		require.True(t, row.ResolvedBinding)
	}
	require.Equal(t, "read", rows[0].ReferenceKind)
	require.Equal(t, "write", rows[1].ReferenceKind)
	clean, ctx := discardRun(t, &simplification.AuditDiscardMigration{}, read)
	require.Same(t, read, clean[0])
	rows = discardRows(ctx)
	require.Len(t, rows, 1)
	require.True(t, rows[0].Eligible)
	require.Empty(t, rows[0].HoldReason)
}
func TestAuditDiscardChoosesStableBlockingFile(t *testing.T) {
	read := discardUnit(t, "read.go", `package main;import "io/ioutil";var sink=ioutil.Discard`)
	a := discardUnit(t, "a.go", `package main;import "io";var pointer=&io.Discard`)
	z := discardUnit(t, "z.go", `package main;import "io";func f(w io.Writer){io.Discard=w}`)
	for _, files := range [][]*golang.CompilationUnit{{read, a, z}, {z, a, read}} {
		_, ctx := discardRun(t, &simplification.AuditDiscardMigration{}, files...)
		for _, row := range discardRows(ctx) {
			require.Equal(t, "a.go", row.BlockingSourcePath)
		}
	}
}

type discardDamage struct{ visitor.GoVisitor }

func (v *discardDamage) VisitIdentifier(id *java.Identifier, p any) java.J {
	if id.Name == "Discard" {
		copy := *id
		copy.FieldType = nil
		return &copy
	}
	return v.GoVisitor.VisitIdentifier(id, p)
}
func TestDiscardUnresolvedReferenceHoldsOtherFiles(t *testing.T) {
	read := discardUnit(t, "read.go", `package main;import "io/ioutil";var sink=ioutil.Discard`)
	unknown := discardUnit(t, "partial.go", `package main;import "io";var other=io.Discard`)
	unknown = visitor.Init(&discardDamage{}).Visit(unknown, nil).(*golang.CompilationUnit)
	out, _ := discardRun(t, &simplification.PreferIoDiscard{}, read, unknown)
	require.Same(t, read, out[0])
	require.Same(t, unknown, out[1])
	_, ctx := discardRun(t, &simplification.AuditDiscardMigration{}, read, unknown)
	rows := discardRows(ctx)
	require.Len(t, rows, 2)
	require.True(t, rows[0].ResolvedBinding)
	require.False(t, rows[1].ResolvedBinding)
	for _, row := range rows {
		require.Equal(t, "Discard binding is unresolved", row.HoldReason)
		require.Equal(t, "partial.go", row.BlockingSourcePath)
	}
}
func discardTypes(cu *golang.CompilationUnit) []string {
	var values []string
	visitor.Walk(cu, func(t java.Tree) bool {
		if f, ok := t.(*java.FieldAccess); ok && f.Name.Element.Name == "Discard" {
			id := f.Name.Element
			owner := ""
			if id.FieldType != nil {
				owner = matcher.GetFullyQualifiedName(id.FieldType.Owner)
			}
			values = append(values, fmt.Sprintf("%s|%s|%s|%s", printer.Print(f), owner, matcher.GetFullyQualifiedName(id.Type), matcher.GetFullyQualifiedName(f.Type)))
		}
		return true
	})
	return values
}
func TestDiscardFreshBindingAttributionAndIdempotence(t *testing.T) {
	before := discardUnit(t, "main.go", `package main;import old "io/ioutil";func f(){_=old.Discard;_=old.Discard}`)
	original := discardTypes(before)
	source := printer.Print(before)
	out, _ := discardRun(t, &simplification.PreferIoDiscard{}, before)
	after := out[0].(*golang.CompilationUnit)
	require.NotEqual(t, source, printer.Print(after))
	fresh, err := parser.NewGoParser().Parse("main.go", printer.Print(after))
	require.NoError(t, err)
	require.Equal(t, discardTypes(fresh), discardTypes(after))
	require.Contains(t, discardTypes(after)[0], "|io|io.Writer|io.Writer")
	require.Equal(t, original, discardTypes(before))
	require.Equal(t, source, printer.Print(before))
	again, _ := discardRun(t, &simplification.PreferIoDiscard{}, after)
	require.Same(t, after, again[0])
}
