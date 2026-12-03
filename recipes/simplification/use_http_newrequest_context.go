/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package simplification

import (
	"github.com/google/uuid"
	"github.com/moderneinc/recipes-go/diagnostic"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// UseHttpNewRequestWithContext propagates a caller's context instead of creating
// a placeholder context with no cancellation or deadline.
type UseHttpNewRequestWithContext struct{ recipe.ScanningBase }

func (r *UseHttpNewRequestWithContext) Name() string {
	return "org.openrewrite.golang.codequality.UseHttpNewRequestWithContext"
}
func (r *UseHttpNewRequestWithContext) DisplayName() string { return "Use http.NewRequestWithContext" }
func (r *UseHttpNewRequestWithContext) Description() string {
	return "Propagate the enclosing function's single, unmodified context.Context parameter to typed http.NewRequest calls in Go 1.13+ modules. This intentionally connects caller cancellation, deadlines and context values; a nil caller context becomes a request-construction error. Preserve ambiguous, shadowed or unavailable contexts, callback boundaries without their own context, generated/vendor/testdata files and old or unknown module versions. Report decisions without inserting context.TODO(). NewRequest itself is not deprecated."
}
func (r *UseHttpNewRequestWithContext) Tags() []string { return []string{"cleanup", "simplification"} }
func (r *UseHttpNewRequestWithContext) DiagnosticMappings() []diagnostic.Mapping {
	return []diagnostic.Mapping{{DiagnosticID: "noctx", Tool: diagnostic.GolangciLint, HasFix: false}}
}
func (r *UseHttpNewRequestWithContext) DataTables() []recipe.DataTableDescriptor {
	return []recipe.DataTableDescriptor{HttpRequestContextTable.Descriptor()}
}
func (r *UseHttpNewRequestWithContext) InitialValue(*recipe.ExecutionContext) any {
	return newGoModuleVersions()
}
func (r *UseHttpNewRequestWithContext) Scanner(acc any) recipe.TreeVisitor {
	return visitor.Init(&goModuleScanner{acc: acc.(*goModuleVersions)})
}
func (r *UseHttpNewRequestWithContext) Editor() recipe.TreeVisitor {
	return r.EditorWithData(newGoModuleVersions())
}
func (r *UseHttpNewRequestWithContext) EditorWithData(acc any) recipe.TreeVisitor {
	return visitor.Init(&httpRequestContextVisitor{acc: acc.(*goModuleVersions)})
}

type httpRequestContextVisitor struct {
	visitor.GoVisitor
	acc   *goModuleVersions
	plans map[uuid.UUID]*httpContextPlan
}

func (v *httpRequestContextVisitor) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	v.plans = map[uuid.UUID]*httpContextPlan{}
	for _, plan := range httpContextPlans(cu, v.acc) {
		recordHttpContext(p, cu, plan)
		if plan.reason == "" {
			v.plans[plan.call.ID] = plan
		}
	}
	if len(v.plans) == 0 {
		return cu
	}
	return v.GoVisitor.VisitCompilationUnit(cu, p)
}
func (v *httpRequestContextVisitor) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	mi = v.GoVisitor.VisitMethodInvocation(mi, p).(*java.MethodInvocation)
	plan := v.plans[mi.ID]
	if plan == nil {
		return mi
	}
	copy := *mi
	name := *mi.Name
	name.Name = "NewRequestWithContext"
	name.Type = plan.replacement.MethodType
	copy.Name = &name
	copy.MethodType = plan.replacement.MethodType
	arg := *plan.context
	arg.ID = uuid.New()
	arg.Prefix = java.EmptySpace
	args := make([]java.RightPadded[java.Expression], 0, len(mi.Arguments.Elements)+1)
	args = append(args, java.RightPadded[java.Expression]{Element: &arg})
	args = append(args, mi.Arguments.Elements...)
	// Retain existing comment-bearing argument padding. Add the separating space
	// only where the original first argument has no whitespace or comments.
	first := args[1].Element
	if first.GetPrefix().Whitespace() == "" && len(first.GetPrefix().Comments()) == 0 {
		args[1].Element = setHttpContextArgPrefix(first, java.SingleSpace)
	}
	copy.Arguments = mi.Arguments
	copy.Arguments.Elements = args
	return &copy
}
