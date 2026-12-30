/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package errorhandling

import (
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// AuditRecover finds calls to the built-in `recover()` function. Recover
// catches panics and should only appear inside deferred functions. Its
// presence often signals unusual control flow that deserves review.
type AuditRecover struct {
	recipe.Base
}

func (r *AuditRecover) Name() string {
	return "org.openrewrite.golang.codequality.AuditRecover"
}
func (r *AuditRecover) DisplayName() string { return "Audit recover() calls" }
func (r *AuditRecover) Description() string {
	return "Find calls to the built-in `recover()` function, which catches panics and signals unusual control flow."
}
func (r *AuditRecover) Tags() []string { return []string{"error-handling"} }

func (r *AuditRecover) Editor() recipe.TreeVisitor {
	return visitor.Init(&auditRecoverVisitor{})
}

type auditRecoverVisitor struct {
	visitor.GoVisitor
	deferDepth int
}

func (v *auditRecoverVisitor) VisitDefer(d *golang.Defer, p any) java.J {
	v.deferDepth++
	d = v.GoVisitor.VisitDefer(d, p).(*golang.Defer)
	v.deferDepth--
	return d
}

func (v *auditRecoverVisitor) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	mi = v.GoVisitor.VisitMethodInvocation(mi, p).(*java.MethodInvocation)

	// Match: recover() — built-in, so no Select and Name == "recover".
	if mi.Select != nil || mi.Name.Name != "recover" {
		return mi
	}

	// recover() inside a deferred function is the correct usage; only flag
	// calls outside a deferred function, which signal unusual control flow.
	if v.deferDepth > 0 {
		return mi
	}

	return mi.WithMarkers(
		java.MarkupInfo(mi.Markers, "`recover` only stops a panic when a deferred function calls it directly. This call is outside any `defer`, so it does nothing unless the function around it is deferred."),
	)
}
