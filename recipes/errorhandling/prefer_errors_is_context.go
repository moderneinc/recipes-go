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

// Replaces `err == context.Canceled` and `err == context.DeadlineExceeded` with
// `errors.Is` (and the negated forms) when wrapper-aware matching is intended.
type PreferErrorsIsContext struct {
	errorsIsRecipe
}

func (r *PreferErrorsIsContext) Name() string {
	return "org.openrewrite.golang.codequality.PreferErrorsIsContext"
}
func (r *PreferErrorsIsContext) DisplayName() string {
	return "Prefer errors.Is for context error comparison"
}
func (r *PreferErrorsIsContext) Description() string {
	return "Replace `err == context.Canceled` and `err == context.DeadlineExceeded` with `errors.Is` when wrapper-aware matching is intended. `errors.Is` unwraps errors and can invoke custom `Is` methods, changing results and side effects. Exact identity checks are legitimate, especially for `io.Reader` EOF contracts; select this recipe deliberately. Requires a known owning module with Go 1.13 or newer; uncertain cases are held for review."
}
func (r *PreferErrorsIsContext) Tags() []string { return []string{"error-handling"} }

func (r *PreferErrorsIsContext) DiagnosticMappings() []diagnostic.Mapping {
	return []diagnostic.Mapping{
		{DiagnosticID: "errorlint", Tool: diagnostic.GolangciLint, HasFix: true},
	}
}

func (r *PreferErrorsIsContext) EditorWithData(acc any) recipe.TreeVisitor {
	return visitor.Init(&preferErrorsIsContextVisitor{errorsIsVisitor: errorsIsVisitor{acc: acc.(*errorsIsAcc)}})
}

type preferErrorsIsContextVisitor struct {
	errorsIsVisitor
}

func (v *preferErrorsIsContextVisitor) VisitBinary(bin *java.Binary, p any) java.J {
	bin = v.GoVisitor.VisitBinary(bin, p).(*java.Binary)

	if bin.Operator.Element != java.Equal && bin.Operator.Element != java.NotEqual {
		return bin
	}
	for _, name := range []string{"Canceled", "DeadlineExceeded"} {
		if errExpr, sentinel, ok := v.matchSentinel(bin, "context", name, p); ok {
			return rewriteToErrorsIs(v, &v.errorsIsVisitor, bin, errExpr, sentinel, p)
		}
	}
	return bin
}
