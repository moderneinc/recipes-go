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

// Replaces `err == os.ErrInvalid` with `errors.Is(err, os.ErrInvalid)` for
// deliberately selected wrapper-aware matching.
type PreferErrorsIsOsInvalid struct {
	errorsIsRecipe
}

func (r *PreferErrorsIsOsInvalid) Name() string {
	return "org.openrewrite.golang.codequality.PreferErrorsIsOsInvalid"
}
func (r *PreferErrorsIsOsInvalid) DisplayName() string {
	return "Prefer errors.Is for os.ErrInvalid comparison"
}
func (r *PreferErrorsIsOsInvalid) Description() string {
	return "Replace `err == os.ErrInvalid` with `errors.Is(err, os.ErrInvalid)` when wrapper-aware matching is intended. `errors.Is` unwraps errors and can invoke custom `Is` methods, changing results and side effects. Exact identity checks are legitimate, especially for `io.Reader` EOF contracts; select this recipe deliberately. Requires a known owning module with Go 1.13 or newer; uncertain cases are held for review."
}
func (r *PreferErrorsIsOsInvalid) Tags() []string { return []string{"error-handling"} }

func (r *PreferErrorsIsOsInvalid) DiagnosticMappings() []diagnostic.Mapping {
	return []diagnostic.Mapping{
		{DiagnosticID: "errorlint", Tool: diagnostic.GolangciLint, HasFix: true},
	}
}

func (r *PreferErrorsIsOsInvalid) EditorWithData(acc any) recipe.TreeVisitor {
	return visitor.Init(&preferErrorsIsOsVisitor{errorsIsVisitor: errorsIsVisitor{acc: acc.(*errorsIsAcc)}})
}

type preferErrorsIsOsVisitor struct {
	errorsIsVisitor
}

func (v *preferErrorsIsOsVisitor) VisitBinary(bin *java.Binary, p any) java.J {
	bin = v.GoVisitor.VisitBinary(bin, p).(*java.Binary)

	if bin.Operator.Element != java.Equal && bin.Operator.Element != java.NotEqual {
		return bin
	}
	if errExpr, sentinel, ok := v.matchSentinel(bin, "os", "ErrInvalid", p); ok {
		return rewriteToErrorsIs(v, &v.errorsIsVisitor, bin, errExpr, sentinel, p)
	}
	return bin
}
