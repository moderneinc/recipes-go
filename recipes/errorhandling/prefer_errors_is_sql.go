/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package errorhandling

import (
	"github.com/moderneinc/recipes-go/diagnostic"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// Replaces `err == sql.ErrNoRows` with `errors.Is(err, sql.ErrNoRows)` (and the
// negated form) when wrapper-aware matching is intended.
type PreferErrorsIsSqlNoRows struct {
	errorsIsRecipe
}

func (r *PreferErrorsIsSqlNoRows) Name() string {
	return "org.openrewrite.golang.codequality.PreferErrorsIsSqlNoRows"
}
func (r *PreferErrorsIsSqlNoRows) DisplayName() string {
	return "Prefer errors.Is for sql.ErrNoRows comparison"
}
func (r *PreferErrorsIsSqlNoRows) Description() string {
	return "Replace `err == sql.ErrNoRows` with `errors.Is(err, sql.ErrNoRows)` and `err != sql.ErrNoRows` with `!errors.Is(err, sql.ErrNoRows)` when wrapper-aware matching is intended. `errors.Is` unwraps errors and can invoke custom `Is` methods, changing results and side effects. Exact identity checks are legitimate, especially for `io.Reader` EOF contracts; select this recipe deliberately. Requires a known owning module with Go 1.13 or newer; uncertain cases are held for review."
}
func (r *PreferErrorsIsSqlNoRows) Tags() []string { return []string{"error-handling"} }

func (r *PreferErrorsIsSqlNoRows) DiagnosticMappings() []diagnostic.Mapping {
	return []diagnostic.Mapping{
		{DiagnosticID: "errorlint", Tool: diagnostic.GolangciLint, HasFix: true},
	}
}

func (r *PreferErrorsIsSqlNoRows) EditorWithData(acc any) recipe.TreeVisitor {
	return visitor.Init(&preferErrorsIsSqlVisitor{errorsIsVisitor: errorsIsVisitor{acc: acc.(*errorsIsAcc)}})
}

type preferErrorsIsSqlVisitor struct {
	errorsIsVisitor
}

func (v *preferErrorsIsSqlVisitor) VisitBinary(bin *java.Binary, p any) java.J {
	bin = v.GoVisitor.VisitBinary(bin, p).(*java.Binary)

	if bin.Operator.Element != java.Equal && bin.Operator.Element != java.NotEqual {
		return bin
	}
	if errExpr, sentinel, ok := v.matchSentinel(bin, "database/sql", p, "ErrNoRows"); ok {
		return rewriteToErrorsIs(v, &v.errorsIsVisitor, bin, errExpr, sentinel, p)
	}
	return bin
}
