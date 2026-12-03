/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package errorhandling

import (
	"fmt"
	"path"

	"github.com/moderneinc/recipes-go/recipes/internal/lstutil"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"

	recipegolang "github.com/openrewrite/rewrite/rewrite-go/pkg/recipe/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/template"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// rewriteToErrorsIs builds `errors.Is(errExpr, sentinel)` (or its negation for a
// `!=` binary) with bin's leading prefix, adding the errors import. It returns
// bin unchanged when either operand is not an error value, since errors.Is
// requires both arguments to be assignable to error.
func rewriteToErrorsIs(v visitor.AfterVisitsProvider, guard *errorsIsVisitor, bin *java.Binary, errExpr, sentinel java.Expression, p any) java.J {
	if !isErrorAssignable(errExpr) || !isErrorAssignable(sentinel) {
		return guard.hold(bin, "operands are not proven assignable to error", p)
	}
	if reason := guard.reason(); reason != "" {
		return guard.hold(bin, reason, p)
	}
	if hasErrorsIsComments(bin) {
		return guard.hold(bin, "operand or operator comments require preservation", p)
	}
	if sentinel == bin.Left && !guard.stableErrorsIsSentinel(sentinel) {
		return guard.hold(bin, "left sentinel evaluation cannot safely move after the right operand", p)
	}

	// The leading whitespace lives on the outermost element, so carry the
	// binary's prefix onto whichever node ends up outermost.
	prefix := getLeadingPrefixExpr(bin)

	tmpl := errorsIsTmpl
	if bin.Operator.Element == java.NotEqual {
		tmpl = notErrorsIsTmpl
	}
	isCall, ok := tmpl.Instantiate(template.NewMatchResult().
		Bind(errorsIsErr, errExpr).
		Bind(errorsIsSentinel, sentinel)).(java.Expression)
	if !ok {
		return bin
	}
	recipegolang.MaybeAddImport(v, "errors", nil, false)
	return lstutil.SetExprPrefix(isCall, prefix)
}

var (
	errorsIsErr      = template.Expr("err").WithType("error")
	errorsIsSentinel = template.Expr("sentinel").WithType("error")
	errorsIsTmpl     = template.ExpressionTemplate(fmt.Sprintf("errors.Is(%s, %s)", errorsIsErr, errorsIsSentinel)).
				Captures(errorsIsErr, errorsIsSentinel).
				Imports("errors").
				Build()
	notErrorsIsTmpl = template.ExpressionTemplate(fmt.Sprintf("!errors.Is(%s, %s)", errorsIsErr, errorsIsSentinel)).
			Captures(errorsIsErr, errorsIsSentinel).
			Imports("errors").
			Build()
)

// matchSentinel checks all named package sentinels before reporting an
// unresolved comparison as held.
func (v *errorsIsVisitor) matchSentinel(bin *java.Binary, pkg string, p any, names ...string) (java.Expression, java.Expression, bool) {
	for _, name := range names {
		if isSentinel(bin.Right, pkg, name) && v.sentinelImported(bin.Right, pkg) {
			return bin.Left, bin.Right, true
		}
		if isSentinel(bin.Left, pkg, name) && v.sentinelImported(bin.Left, pkg) {
			return bin.Right, bin.Left, true
		}
	}
	for _, e := range []java.Expression{bin.Left, bin.Right} {
		var id *java.Identifier
		switch n := e.(type) {
		case *java.Identifier:
			id = n
		case *java.FieldAccess:
			id = n.Name.Element
		}
		for _, name := range names {
			if id != nil && id.Name == name {
				v.hold(bin, "exact standard sentinel identity or error attribution is unproven", p)
				return nil, nil, false
			}
		}
	}
	return nil, nil, false
}

// isSentinel reports whether expr is the package-qualified value `pkg.name`.
func isSentinel(expr java.Expression, pkg, name string) bool {
	var id *java.Identifier
	switch e := expr.(type) {
	case *java.FieldAccess:
		id = e.Name.Element
		qualifier, ok := e.Target.(*java.Identifier)
		if !ok || qualifier.FieldType != nil || !exactErrorsIsType(qualifier.Type, pkg) {
			return false
		}
	case *java.Identifier:
		id = e
	default:
		return false
	}
	return id != nil && id.Name == name && id.FieldType != nil && id.FieldType.Name == name &&
		exactErrorsIsType(id.FieldType.Owner, pkg) && isErrorAssignable(expr) &&
		matcher.IsAssignableTo(id.Type, "error") && matcher.IsAssignableTo(id.FieldType.Type, "error")
}

// Only identifiers and proven package fields can move to the second argument.
// A generic field receiver may call, receive, dereference or panic.
func (v *errorsIsVisitor) stableErrorsIsSentinel(expr java.Expression) bool {
	if _, ok := expr.(*java.Identifier); ok {
		return true
	}
	if fa, ok := expr.(*java.FieldAccess); ok && fa.Name.Element != nil && fa.Name.Element.FieldType != nil {
		id, ok := fa.Target.(*java.Identifier)
		owner := errorsIsOwner(fa.Name.Element.FieldType.Owner)
		return ok && owner != "" && id.FieldType == nil && id.Type != nil &&
			exactErrorsIsType(id.Type, owner) && v.sentinelImported(expr, owner)
	}
	return false
}
func errorsIsOwner(t java.JavaType) string {
	if c, ok := t.(*java.JavaTypeClass); ok {
		return c.FullyQualifiedName
	}
	return ""
}

type errorsIsCommentScanner struct {
	visitor.GoVisitor
	found bool
}

func (s *errorsIsCommentScanner) VisitSpace(space java.Space, p any) java.Space {
	if len(space.Comments()) > 0 {
		s.found = true
	}
	return space
}
func hasErrorsIsComments(bin *java.Binary) bool {
	s := visitor.Init(&errorsIsCommentScanner{})
	// The outer prefix is retained; internal trivia is not rebuilt by templates.
	s.Visit(bin.WithPrefix(java.EmptySpace), nil)
	return s.found
}

func (v *errorsIsVisitor) sentinelImported(expr java.Expression, pkg string) bool {
	if v.cu == nil || v.cu.Imports == nil {
		return false
	}
	qualifier := "."
	if fa, ok := expr.(*java.FieldAccess); ok {
		id, ok := fa.Target.(*java.Identifier)
		if !ok {
			return false
		}
		qualifier = id.Name
	}
	for _, rp := range v.cu.Imports.Elements {
		i := rp.Element
		if i == nil || i.Path() != pkg {
			continue
		}
		name := path.Base(pkg)
		if i.Alias != nil && i.Alias.Element != nil {
			name = i.Alias.Element.Name
		}
		if name == qualifier {
			return true
		}
	}
	return false
}
