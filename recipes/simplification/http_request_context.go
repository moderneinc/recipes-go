/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package simplification

import (
	"fmt"
	"strings"

	"github.com/moderneinc/recipes-go/recipes/internal/lstutil"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/template"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

type HttpRequestContextRow struct {
	SourcePath, CallExpression, Function, ContextParameter, ModuleGoVersion string
	ResolvedCallee, Eligible                                                bool
	Reason                                                                  string
}

var HttpRequestContextTable = recipe.NewDataTable[HttpRequestContextRow]("org.openrewrite.golang.codequality.HttpRequestContextDecisions", "HTTP request context decisions", "Typed request constructors and caller-context propagation prerequisites. An eligible call intentionally gains caller cancellation, deadlines and values; held sites are not vulnerability findings.", []recipe.ColumnDescriptor{
	{Name: "sourcePath", DisplayName: "Source path", Description: "File containing the request constructor.", Type: "String"},
	{Name: "callExpression", DisplayName: "Call expression", Description: "Written request constructor.", Type: "String"},
	{Name: "function", DisplayName: "Function", Description: "Nearest enclosing function, or anonymous for a function literal.", Type: "String"},
	{Name: "contextParameter", DisplayName: "Context parameter", Description: "Single compiler-attributed context.Context parameter considered for propagation.", Type: "String"},
	{Name: "moduleGoVersion", DisplayName: "Module Go version", Description: "Nearest loaded go.mod go directive, or empty when unknown.", Type: "String"},
	{Name: "resolvedCallee", DisplayName: "Resolved callee", Description: "Whether the compiler signature resolves to net/http.NewRequest; unresolved imported selectors are audit candidates only.", Type: "Boolean"},
	{Name: "eligible", DisplayName: "Eligible", Description: "Whether binding, scope and Go version prerequisites permit caller-context propagation.", Type: "Boolean"},
	{Name: "reason", DisplayName: "Reason", Description: "Primary reason a call is held; empty when eligible.", Type: "String"},
})
var httpNewRequestMatcher = matcher.NewMethodMatcher("net/http NewRequest(..)")

type httpContextRef struct {
	id     *java.Identifier
	cursor *visitor.Cursor
}
type httpContextSite struct {
	call   *java.MethodInvocation
	cursor *visitor.Cursor
}
type httpContextInventory struct {
	visitor.GoVisitor
	refs  []httpContextRef
	calls []httpContextSite
}

func (v *httpContextInventory) PreVisit(t java.Tree, p any) java.Tree {
	switch n := t.(type) {
	case *java.Identifier:
		v.refs = append(v.refs, httpContextRef{n, v.Cursor()})
	case *java.MethodInvocation:
		if typedHttpNewRequest(n) || unresolvedHttpNewRequest(n) {
			v.calls = append(v.calls, httpContextSite{n, v.Cursor()})
		}
	}
	return t
}

type httpContextPlan struct {
	call                      *java.MethodInvocation
	context                   *java.Identifier
	function, version, reason string
	replacement               *java.MethodInvocation
}

func httpContextPlans(cu *golang.CompilationUnit, acc *goModuleVersions) []*httpContextPlan {
	inv := &httpContextInventory{}
	visitor.Init(inv).Visit(cu, nil)
	plans := []*httpContextPlan{}
	for _, site := range inv.calls {
		p := &httpContextPlan{call: site.call}
		p.version, _ = acc.atLeast(cu.SourcePath, 13)
		p.reason = p.inspect(site, inv, cu, acc)
		plans = append(plans, p)
	}
	return plans
}
func httpContextOwner(c *visitor.Cursor) *java.MethodDeclaration {
	for ; c != nil; c = c.Parent() {
		if m, ok := c.Value().(*java.MethodDeclaration); ok {
			return m
		}
	}
	return nil
}
func (p *httpContextPlan) inspect(site httpContextSite, inv *httpContextInventory, cu *golang.CompilationUnit, acc *goModuleVersions) string {
	if !typedHttpNewRequest(site.call) {
		return "request constructor attribution unavailable"
	}
	if site.call.Select == nil {
		return "unqualified constructor requires import binding review"
	}
	fn := httpContextOwner(site.cursor)
	if fn == nil {
		return "request is outside a function"
	}
	p.function = fn.Name.Name
	if p.function == "" {
		p.function = "anonymous"
	}
	contexts := []*java.Identifier{}
	for _, rp := range fn.Parameters.Elements {
		vd, ok := rp.Element.(*java.VariableDeclarations)
		if !ok || vd.Varargs != nil {
			continue
		}
		for _, v := range vd.Variables {
			id := v.Element.Name
			if id != nil && matcher.IsOfClassType(id.Type, "context.Context") {
				contexts = append(contexts, id)
			}
		}
	}
	if len(contexts) == 0 {
		return "enclosing function has no context.Context parameter"
	}
	if len(contexts) != 1 {
		return "multiple context.Context parameters require selection"
	}
	p.context = contexts[0]
	id := p.context
	if id.Name == "_" || id.Name == "" || id.FieldType == nil || !matcher.IsSameGoType(id.Type, id.FieldType.Type) {
		return "context parameter binding unavailable"
	}
	if _, ok := id.FieldType.Owner.(*java.JavaTypeMethod); !ok {
		return "context parameter owner unavailable"
	}
	// A context captured by a callback has a different lifetime. Only the nearest
	// function's own parameter is considered, never an outer function's context.
	for _, r := range inv.refs {
		if r.id == id || r.id.Name != id.Name || !readDirWithin(r.cursor, fn.ID) || !httpContextValueRef(r) {
			continue
		}
		if r.id.FieldType != id.FieldType {
			return "context name is shadowed or its binding is unresolved"
		}
		if r.cursor.Parent() == nil {
			continue
		}
		operand := java.Expression(r.id)
		cursor := r.cursor
		for cursor.Parent() != nil {
			parens, ok := cursor.Parent().Value().(*java.Parentheses)
			if !ok || parens.Tree.Element != operand {
				break
			}
			operand = parens
			cursor = cursor.Parent()
		}
		if cursor.Parent() == nil {
			continue
		}
		switch parent := cursor.Parent().Value().(type) {
		case *java.Assignment:
			if parent.Variable == operand {
				return "context parameter is reassigned"
			}
		case *golang.MultiAssignment:
			for _, v := range parent.Variables {
				if v.Element == operand {
					return "context parameter is reassigned"
				}
			}
		case *java.Unary, *golang.Unary:
			return "context parameter has an address or unary use requiring review"
		}
	}
	path := "/" + strings.ReplaceAll(cu.SourcePath, "\\", "/")
	if strings.Contains(path, "/vendor/") || strings.Contains(path, "/testdata/") {
		return "vendored or testdata source requires owner review"
	}
	if httpContextGenerated(cu) {
		return "generated source requires generator changes"
	}
	if _, reason := acc.atLeast(cu.SourcePath, 13); reason != "" {
		return reason
	}
	if len(site.call.Arguments.Elements) != 3 {
		return "request argument structure unavailable"
	}
	values := template.NewMatchResult().Bind(nrcContext, id).Bind(nrcMethod, site.call.Arguments.Elements[0].Element).Bind(nrcURL, site.call.Arguments.Elements[1].Element).Bind(nrcBody, site.call.Arguments.Elements[2].Element)
	next, ok := httpCallerContextTemplate.Instantiate(values).(*java.MethodInvocation)
	if !ok || next.MethodType == nil || len(next.MethodType.ParameterTypes) != 4 {
		return "replacement method attribution unavailable"
	}
	p.replacement = next
	return ""
}

// Match Go's generated-file convention in comments before the package clause.
// The LST preserves CR characters that go/ast removes from comment text.
func httpContextGenerated(cu *golang.CompilationUnit) bool {
	for _, comment := range cu.Prefix.Comments() {
		text := "//" + comment.Text
		if comment.Multiline {
			text = "/*" + comment.Text + "*/"
		}
		text = strings.ReplaceAll(text, "\r", "")
		for _, line := range strings.Split(text, "\n") {
			if strings.HasPrefix(line, "// Code generated ") && strings.HasSuffix(line, " DO NOT EDIT.") {
				return true
			}
		}
	}
	return false
}

func httpContextValueRef(r httpContextRef) bool {
	if r.cursor.Parent() == nil {
		return false
	}
	switch p := r.cursor.Parent().Value().(type) {
	case *java.MethodInvocation:
		return p.Name != r.id
	case *java.FieldAccess:
		return p.Name.Element != r.id
	case *java.MethodDeclaration:
		return p.Name != r.id
	case *java.Import:
		return false
	}
	return true
}

var (
	nrcContext = template.Expr("nrcContext")
	nrcMethod  = template.Expr("nrcMethod")
	nrcURL     = template.Expr("nrcURL")
	nrcBody    = template.Expr("nrcBody")
)
var httpCallerContextTemplate = template.ExpressionTemplate(fmt.Sprintf("http.NewRequestWithContext(%s, %s, %s, %s)", nrcContext, nrcMethod, nrcURL, nrcBody)).Captures(nrcContext, nrcMethod, nrcURL, nrcBody).Imports("net/http").Build()

func setHttpContextArgPrefix(e java.Expression, prefix java.Space) java.Expression {
	return lstutil.SetExprPrefix(e, prefix)
}
func recordHttpContext(p any, cu *golang.CompilationUnit, plan *httpContextPlan) {
	ctx, ok := p.(*recipe.ExecutionContext)
	if !ok {
		return
	}
	name := ""
	if plan.context != nil {
		name = plan.context.Name
	}
	HttpRequestContextTable.InsertRow(ctx, HttpRequestContextRow{SourcePath: cu.SourcePath, CallExpression: strings.TrimSpace(printer.Print(plan.call)), Function: plan.function, ContextParameter: name, ModuleGoVersion: plan.version, Eligible: plan.reason == "", ResolvedCallee: typedHttpNewRequest(plan.call), Reason: plan.reason})
}

type AuditHttpRequestContext struct{ recipe.ScanningBase }

func (r *AuditHttpRequestContext) Name() string {
	return "org.openrewrite.golang.codequality.AuditHttpRequestContext"
}
func (r *AuditHttpRequestContext) DisplayName() string { return "Audit HTTP request caller contexts" }
func (r *AuditHttpRequestContext) Description() string {
	return "Report typed http.NewRequest calls and prerequisites for propagating a caller context, including missing or ambiguous parameters, binding hazards and module compatibility. Does not edit source or add markers; a hold is not a vulnerability finding."
}
func (r *AuditHttpRequestContext) DataTables() []recipe.DataTableDescriptor {
	return []recipe.DataTableDescriptor{HttpRequestContextTable.Descriptor()}
}
func (r *AuditHttpRequestContext) InitialValue(*recipe.ExecutionContext) any {
	return newGoModuleVersions()
}
func (r *AuditHttpRequestContext) Scanner(acc any) recipe.TreeVisitor {
	return visitor.Init(&goModuleScanner{acc: acc.(*goModuleVersions)})
}
func (r *AuditHttpRequestContext) EditorWithData(acc any) recipe.TreeVisitor {
	return visitor.Init(&httpContextAuditVisitor{acc: acc.(*goModuleVersions)})
}

type httpContextAuditVisitor struct {
	visitor.GoVisitor
	acc *goModuleVersions
}

func (v *httpContextAuditVisitor) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	for _, plan := range httpContextPlans(cu, v.acc) {
		recordHttpContext(p, cu, plan)
	}
	return cu
}

func typedHttpNewRequest(call *java.MethodInvocation) bool {
	return call.Name != nil && call.Name.Name == "NewRequest" && call.MethodType != nil && httpNewRequestMatcher.MatchesMethod(call.MethodType)
}
func unresolvedHttpNewRequest(call *java.MethodInvocation) bool {
	if call.Name == nil || call.Name.Name != "NewRequest" || call.MethodType != nil || call.Select == nil {
		return false
	}
	id, ok := call.Select.Element.(*java.Identifier)
	return ok && id.FieldType == nil && matcher.IsOfClassType(id.Type, "net/http")
}
