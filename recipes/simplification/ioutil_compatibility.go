/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package simplification

import (
	"fmt"
	"strings"

	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	recipegolang "github.com/openrewrite/rewrite/rewrite-go/pkg/recipe/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/template"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// A host toolchain does not establish the minimum supported consumer Go version.
// Scan each supplied go.mod and let the nearest module govern its source files.
type ioutilGo116Recipe struct{ recipe.ScanningBase }

func (ioutilGo116Recipe) InitialValue(*recipe.ExecutionContext) any { return newReadDirAcc() }
func (ioutilGo116Recipe) Scanner(acc any) recipe.TreeVisitor {
	return visitor.Init(&readDirScanner{acc: acc.(*readDirAcc)})
}

type ioutilCallEditor struct {
	visitor.GoVisitor
	acc                     *readDirAcc
	from, target, qualifier string
	captures                []*template.Capture
	replacement             *template.GoTemplate
	changed                 bool
}

func newIoutilCallEditor(acc any, from, target, to string, captures ...*template.Capture) recipe.TreeVisitor {
	args := make([]string, len(captures))
	for i, capture := range captures {
		args[i] = fmt.Sprint(capture)
	}
	replacement := template.ExpressionTemplate(target + "." + to + "(" + strings.Join(args, ", ") + ")").Imports(target).Captures(captures...).Build()
	return visitor.Init(&ioutilCallEditor{acc: acc.(*readDirAcc), from: from, target: target, captures: captures, replacement: replacement})
}

func (v *ioutilCallEditor) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	if _, reason := v.acc.version(cu.SourcePath); reason != "" {
		return cu
	}
	for _, part := range strings.Split(strings.ReplaceAll(cu.SourcePath, "\\", "/"), "/") {
		if part == "vendor" {
			return cu
		}
	}
	qualifier, add, reason := ioutilQualifier(cu, v.acc.packages, v.target)
	if reason != "" {
		return cu
	}
	v.qualifier = qualifier
	v.changed = false
	next := v.GoVisitor.VisitCompilationUnit(cu, p)
	if v.changed {
		if add {
			var alias *string
			if qualifier != v.target {
				alias = &qualifier
			}
			recipegolang.MaybeAddImport(v, v.target, alias, false)
		}
		v.DoAfterVisit(recipe.Service[*recipegolang.ImportService](nil).RemoveUnusedImportsVisitor())
	}
	return next
}

func (v *ioutilCallEditor) VisitMethodInvocation(call *java.MethodInvocation, p any) java.J {
	call = v.GoVisitor.VisitMethodInvocation(call, p).(*java.MethodInvocation)
	if call.Name.Name != v.from || call.MethodType == nil || call.MethodType.Name != v.from ||
		!matcher.IsOfClassType(call.MethodType.DeclaringType, "io/ioutil") || call.Select == nil ||
		len(call.Arguments.Elements) != len(v.captures) {
		return call
	}
	qualifier, ok := call.Select.Element.(*java.Identifier)
	if !ok || qualifier.FieldType != nil || !matcher.IsOfClassType(qualifier.Type, "io/ioutil") {
		return call
	}
	values := template.NewMatchResult()
	for i, capture := range v.captures {
		values.Bind(capture, call.Arguments.Elements[i].Element)
	}
	replacement, ok := v.replacement.Instantiate(values).(*java.MethodInvocation)
	if !ok || replacement.MethodType == nil || replacement.Select == nil {
		return call
	}
	target, ok := replacement.Select.Element.(*java.Identifier)
	if !ok {
		return call
	}
	// Preserve argument padding and selector comments while replacing the callee's binding.
	next := *call
	next.MethodType = replacement.MethodType
	name := *call.Name
	name.Name = replacement.Name.Name
	name.Type = replacement.Name.Type
	name.FieldType = replacement.Name.FieldType
	next.Name = &name
	selected := *call.Select
	renamed := *qualifier
	renamed.Name = v.qualifier
	renamed.Type = target.Type
	renamed.FieldType = target.FieldType
	selected.Element = &renamed
	next.Select = &selected
	v.changed = true
	return &next
}
