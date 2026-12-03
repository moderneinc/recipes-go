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

// Replaces `err == net.ErrClosed` with `errors.Is(err, net.ErrClosed)` (and the
// negated form) when wrapper-aware matching is intended.
type PreferErrorsIsNetClosed struct {
	errorsIsRecipe
}

func (r *PreferErrorsIsNetClosed) Name() string {
	return "org.openrewrite.golang.codequality.PreferErrorsIsNetClosed"
}
func (r *PreferErrorsIsNetClosed) DisplayName() string {
	return "Prefer errors.Is for net.ErrClosed comparison"
}
func (r *PreferErrorsIsNetClosed) Description() string {
	return "Replace `err == net.ErrClosed` with `errors.Is(err, net.ErrClosed)` and `err != net.ErrClosed` with `!errors.Is(err, net.ErrClosed)` when wrapper-aware matching is intended. `errors.Is` unwraps errors and can invoke custom `Is` methods, changing results and side effects. Exact identity checks are legitimate, especially for `io.Reader` EOF contracts; select this recipe deliberately. Requires a known owning module with Go 1.13 or newer; uncertain cases are held for review."
}
func (r *PreferErrorsIsNetClosed) Tags() []string { return []string{"error-handling"} }

func (r *PreferErrorsIsNetClosed) DiagnosticMappings() []diagnostic.Mapping {
	return []diagnostic.Mapping{
		{DiagnosticID: "errorlint", Tool: diagnostic.GolangciLint, HasFix: true},
	}
}

func (r *PreferErrorsIsNetClosed) EditorWithData(acc any) recipe.TreeVisitor {
	return visitor.Init(&preferErrorsIsNetVisitor{errorsIsVisitor: errorsIsVisitor{acc: acc.(*errorsIsAcc)}})
}

type preferErrorsIsNetVisitor struct {
	errorsIsVisitor
}

func (v *preferErrorsIsNetVisitor) VisitBinary(bin *java.Binary, p any) java.J {
	bin = v.GoVisitor.VisitBinary(bin, p).(*java.Binary)

	if bin.Operator.Element != java.Equal && bin.Operator.Element != java.NotEqual {
		return bin
	}
	if errExpr, sentinel, ok := v.matchSentinel(bin, "net", "ErrClosed", p); ok {
		return rewriteToErrorsIs(v, &v.errorsIsVisitor, bin, errExpr, sentinel, p)
	}
	return bin
}
