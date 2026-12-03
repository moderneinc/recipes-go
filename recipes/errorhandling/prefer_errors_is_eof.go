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

// Replaces `err == io.EOF` with `errors.Is(err, io.EOF)` (and the negated form)
// when wrapper-aware matching is intended.
type PreferErrorsIsEOF struct {
	errorsIsRecipe
}

func (r *PreferErrorsIsEOF) Name() string {
	return "org.openrewrite.golang.codequality.PreferErrorsIsEOF"
}
func (r *PreferErrorsIsEOF) DisplayName() string {
	return "Prefer errors.Is for io.EOF comparison"
}
func (r *PreferErrorsIsEOF) Description() string {
	return "Replace `err == io.EOF` with `errors.Is(err, io.EOF)` and `err != io.EOF` with `!errors.Is(err, io.EOF)` when wrapper-aware matching is intended. `errors.Is` unwraps errors and can invoke custom `Is` methods, changing results and side effects. Exact identity checks are legitimate, especially for `io.Reader` EOF contracts; select this recipe deliberately. Requires a known owning module with Go 1.13 or newer; uncertain cases are held for review."
}
func (r *PreferErrorsIsEOF) Tags() []string { return []string{"error-handling"} }

func (r *PreferErrorsIsEOF) DiagnosticMappings() []diagnostic.Mapping {
	return []diagnostic.Mapping{
		{DiagnosticID: "errorlint", Tool: diagnostic.GolangciLint, HasFix: true},
	}
}

func (r *PreferErrorsIsEOF) EditorWithData(acc any) recipe.TreeVisitor {
	return visitor.Init(&preferErrorsIsEOFVisitor{errorsIsVisitor: errorsIsVisitor{acc: acc.(*errorsIsAcc)}})
}

type preferErrorsIsEOFVisitor struct {
	errorsIsVisitor
}

func (v *preferErrorsIsEOFVisitor) VisitBinary(bin *java.Binary, p any) java.J {
	bin = v.GoVisitor.VisitBinary(bin, p).(*java.Binary)

	if bin.Operator.Element != java.Equal && bin.Operator.Element != java.NotEqual {
		return bin
	}
	if errExpr, sentinel, ok := v.matchSentinel(bin, "io", "EOF", p); ok {
		return rewriteToErrorsIs(v, &v.errorsIsVisitor, bin, errExpr, sentinel, p)
	}
	return bin
}
