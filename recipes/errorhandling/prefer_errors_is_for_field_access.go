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

// PreferErrorsIsForFieldAccess replaces `err == sentinel` with `errors.Is(err, sentinel)`
// where the sentinel is a package-qualified value (FieldAccess like `sql.ErrNoRows`,
// `io.EOF`, etc.). Select this conversion only when wrapper-aware matching is intended.
type PreferErrorsIsForFieldAccess struct {
	errorsIsRecipe
}

func (r *PreferErrorsIsForFieldAccess) Name() string {
	return "org.openrewrite.golang.codequality.PreferErrorsIsForFieldAccess"
}
func (r *PreferErrorsIsForFieldAccess) DisplayName() string {
	return "Prefer errors.Is for package-qualified sentinel comparison"
}
func (r *PreferErrorsIsForFieldAccess) Description() string {
	return "Replace `err == sentinel` with `errors.Is(err, sentinel)` where the sentinel is a package-qualified value (e.g., `sql.ErrNoRows`). Use `errors.Is` when wrapper-aware matching is intended. `errors.Is` unwraps errors and can invoke custom `Is` methods, changing results and side effects. Exact identity checks are legitimate, especially for `io.Reader` EOF contracts; select this recipe deliberately. Requires a known owning module with Go 1.13 or newer; uncertain cases are held for review."
}
func (r *PreferErrorsIsForFieldAccess) Tags() []string { return []string{"error-handling", "lint"} }

func (r *PreferErrorsIsForFieldAccess) DiagnosticMappings() []diagnostic.Mapping {
	return []diagnostic.Mapping{
		{DiagnosticID: "errorlint", Tool: diagnostic.GolangciLint, HasFix: true},
	}
}

func (r *PreferErrorsIsForFieldAccess) EditorWithData(acc any) recipe.TreeVisitor {
	return visitor.Init(&preferErrorsIsForFieldAccessVisitor{errorsIsVisitor: errorsIsVisitor{acc: acc.(*errorsIsAcc)}})
}

type preferErrorsIsForFieldAccessVisitor struct {
	errorsIsVisitor
}

func (v *preferErrorsIsForFieldAccessVisitor) VisitBinary(bin *java.Binary, p any) java.J {
	bin = v.GoVisitor.VisitBinary(bin, p).(*java.Binary)

	if bin.Operator.Element != java.Equal && bin.Operator.Element != java.NotEqual {
		return bin
	}

	leftIsFieldAccess := isPackageQualifiedSentinel(bin.Left)
	rightIsFieldAccess := isPackageQualifiedSentinel(bin.Right)

	if !leftIsFieldAccess && !rightIsFieldAccess {
		return bin
	}

	// Determine which side is the sentinel and which is the error expression.
	var errExpr, sentinel java.Expression
	if rightIsFieldAccess {
		errExpr = bin.Left
		sentinel = bin.Right
	} else {
		errExpr = bin.Right
		sentinel = bin.Left
	}

	// Skip `err == nil` — nil is an Identifier, not a FieldAccess, but be safe.
	if ident, ok := sentinel.(*java.Identifier); ok && ident.Name == "nil" {
		return bin
	}

	return rewriteToErrorsIs(v, &v.errorsIsVisitor, bin, errExpr, sentinel, p)
}

// isPackageQualifiedSentinel checks if the expression is a FieldAccess
// whose field name starts with "Err" or is "EOF", indicating a package-qualified
// error sentinel (e.g., sql.ErrNoRows, io.EOF).
func isPackageQualifiedSentinel(expr java.Expression) bool {
	fa, ok := expr.(*java.FieldAccess)
	if !ok {
		return false
	}
	if fa.Name.Element == nil {
		return false
	}
	name := fa.Name.Element.Name
	if len(name) >= 3 && name[:3] == "Err" {
		return true
	}
	return name == "EOF"
}
