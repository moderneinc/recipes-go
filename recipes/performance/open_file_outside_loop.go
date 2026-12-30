/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package performance

import (
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// OpenFileOutsideLoop finds `os.Open()` or `os.Create()` calls inside
// for/range loops. Opening files in tight loops should use a single open
// outside the loop.
type OpenFileOutsideLoop struct {
	recipe.Base
}

func (r *OpenFileOutsideLoop) Name() string {
	return "org.openrewrite.golang.codequality.OpenFileOutsideLoop"
}
func (r *OpenFileOutsideLoop) DisplayName() string { return "Open file outside loop" }
func (r *OpenFileOutsideLoop) Description() string {
	return "Find `os.Open()` or `os.Create()` calls inside for/range loops. Opening files in tight loops should use a single open outside the loop."
}
func (r *OpenFileOutsideLoop) Tags() []string { return []string{"performance"} }

func (r *OpenFileOutsideLoop) Editor() recipe.TreeVisitor {
	return visitor.Init(&openFileOutsideLoopVisitor{})
}

type openFileOutsideLoopVisitor struct {
	visitor.GoVisitor
	insideLoop int
}

func (v *openFileOutsideLoopVisitor) VisitForLoop(forLoop *java.ForLoop, p any) java.J {
	v.insideLoop++
	forLoop = v.GoVisitor.VisitForLoop(forLoop, p).(*java.ForLoop)
	v.insideLoop--
	return forLoop
}

func (v *openFileOutsideLoopVisitor) VisitForEachLoop(forEach *java.ForEachLoop, p any) java.J {
	v.insideLoop++
	forEach = v.GoVisitor.VisitForEachLoop(forEach, p).(*java.ForEachLoop)
	v.insideLoop--
	return forEach
}

func (v *openFileOutsideLoopVisitor) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	mi = v.GoVisitor.VisitMethodInvocation(mi, p).(*java.MethodInvocation)

	if v.insideLoop == 0 {
		return mi
	}

	if mi.Select == nil {
		return mi
	}

	ident, ok := mi.Select.Element.(*java.Identifier)
	if !ok || ident.Name != "os" {
		return mi
	}

	name := mi.Name.Name
	if name != "Open" && name != "Create" {
		return mi
	}

	return mi.WithMarkers(
		java.MarkupInfo(mi.Markers, "This opens a file on every pass through the loop. If it is always the same file, open it once before the loop."),
	)
}
