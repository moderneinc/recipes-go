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
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
	"github.com/stretchr/testify/require"
	"testing"
)

const contextAttributionSource = `package p;import("context";"net/http");func f(ctx context.Context)(*http.Request,error){return http.NewRequest("GET","https://example.com",nil)}`

func TestHttpContextAuditAndFreshAttribution(t *testing.T) {
	source := readDirSource(t, contextAttributionSource)
	before, err := parser.NewGoParser().Parse("main.go", source)
	require.NoError(t, err)
	original := readDirTypes(before)
	audited, ctx := applyReadDir(t, &simplification.AuditHttpRequestContext{}, before)
	require.Same(t, before, audited)
	value, _ := ctx.GetMessage(recipe.DataTableStoreKey)
	store := value.(*recipe.InMemoryDataTableStore)
	rows := store.GetRows(simplification.HttpRequestContextTable.Descriptor().Name, "")
	require.Len(t, rows, 1)
	row := rows[0].(simplification.HttpRequestContextRow)
	require.True(t, row.Eligible)
	require.True(t, row.ResolvedCallee)
	require.Equal(t, "ctx", row.ContextParameter)
	after, _ := applyReadDir(t, &simplification.UseHttpNewRequestWithContext{}, before)
	require.NotSame(t, before, after)
	fresh, err := parser.NewGoParser().Parse("main.go", printer.Print(after))
	require.NoError(t, err)
	require.Equal(t, readDirTypes(fresh), readDirTypes(after))
	require.Equal(t, source, printer.Print(before))
	require.Equal(t, original, readDirTypes(before))
	again, _ := applyReadDir(t, &simplification.UseHttpNewRequestWithContext{}, after)
	require.Same(t, after, again)
}

type missingHttpContextType struct {
	visitor.GoVisitor
	parameter bool
}

func (v *missingHttpContextType) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	mi = v.GoVisitor.VisitMethodInvocation(mi, p).(*java.MethodInvocation)
	if !v.parameter && mi.Name.Name == "NewRequest" {
		copy := *mi
		copy.MethodType = nil
		return &copy
	}
	return mi
}
func (v *missingHttpContextType) VisitIdentifier(id *java.Identifier, p any) java.J {
	id = v.GoVisitor.VisitIdentifier(id, p).(*java.Identifier)
	if v.parameter && id.Name == "ctx" {
		copy := *id
		copy.FieldType = nil
		return &copy
	}
	return id
}
func TestHttpContextHoldsMissingAttribution(t *testing.T) {
	for _, parameter := range []bool{false, true} {
		before, err := parser.NewGoParser().Parse("main.go", readDirSource(t, contextAttributionSource))
		require.NoError(t, err)
		broken := visitor.Init(&missingHttpContextType{parameter: parameter}).Visit(before, nil).(*golang.CompilationUnit)
		after, ctx := applyReadDir(t, &simplification.UseHttpNewRequestWithContext{}, broken)
		require.Same(t, broken, after)
		value, _ := ctx.GetMessage(recipe.DataTableStoreKey)
		rows := value.(*recipe.InMemoryDataTableStore).GetRows(simplification.HttpRequestContextTable.Descriptor().Name, "")
		require.Len(t, rows, 1)
		row := rows[0].(simplification.HttpRequestContextRow)
		require.False(t, row.Eligible)
		require.Equal(t, parameter, row.ResolvedCallee)
	}
}
