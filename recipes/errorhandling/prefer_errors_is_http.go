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

// Replaces `err == http.ErrServerClosed` with
// `errors.Is(err, http.ErrServerClosed)` (and the negated form) for deliberately
// selected wrapper-aware matching.
type PreferErrorsIsHttpServerClosed struct {
	errorsIsRecipe
}

func (r *PreferErrorsIsHttpServerClosed) Name() string {
	return "org.openrewrite.golang.codequality.PreferErrorsIsHttpServerClosed"
}
func (r *PreferErrorsIsHttpServerClosed) DisplayName() string {
	return "Prefer errors.Is for http.ErrServerClosed comparison"
}
func (r *PreferErrorsIsHttpServerClosed) Description() string {
	return "Replace `err == http.ErrServerClosed` with `errors.Is(err, http.ErrServerClosed)` and `err != http.ErrServerClosed` with `!errors.Is(err, http.ErrServerClosed)` when wrapper-aware matching is intended. `errors.Is` unwraps errors and can invoke custom `Is` methods, changing results and side effects. Exact identity checks are legitimate, especially for `io.Reader` EOF contracts; select this recipe deliberately. Requires a known owning module with Go 1.13 or newer; uncertain cases are held for review."
}
func (r *PreferErrorsIsHttpServerClosed) Tags() []string { return []string{"error-handling"} }

func (r *PreferErrorsIsHttpServerClosed) DiagnosticMappings() []diagnostic.Mapping {
	return []diagnostic.Mapping{
		{DiagnosticID: "errorlint", Tool: diagnostic.GolangciLint, HasFix: true},
	}
}

func (r *PreferErrorsIsHttpServerClosed) EditorWithData(acc any) recipe.TreeVisitor {
	return visitor.Init(&preferErrorsIsHttpVisitor{errorsIsVisitor: errorsIsVisitor{acc: acc.(*errorsIsAcc)}})
}

type preferErrorsIsHttpVisitor struct {
	errorsIsVisitor
}

func (v *preferErrorsIsHttpVisitor) VisitBinary(bin *java.Binary, p any) java.J {
	bin = v.GoVisitor.VisitBinary(bin, p).(*java.Binary)

	if bin.Operator.Element != java.Equal && bin.Operator.Element != java.NotEqual {
		return bin
	}
	if errExpr, sentinel, ok := v.matchSentinel(bin, "net/http", "ErrServerClosed", p); ok {
		return rewriteToErrorsIs(v, &v.errorsIsVisitor, bin, errExpr, sentinel, p)
	}
	return bin
}
