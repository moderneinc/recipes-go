/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package style

import (
	"strings"

	"github.com/google/uuid"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

type TimerCleanupRow struct {
	SourcePath  string
	Constructor string
	Variable    string
	Eligible    bool
	Reason      string
}

var TimerCleanupTable = recipe.NewDataTable[TimerCleanupRow](
	"org.openrewrite.golang.codequality.TimerCleanupDecisions", "Timer cleanup decisions",
	"Constructor sites and local ownership checks for inserting deferred Stop calls. A hold is not a leak finding; escaped resources require review of the receiving owner.",
	[]recipe.ColumnDescriptor{
		{Name: "sourcePath", DisplayName: "Source path", Description: "File containing the constructor.", Type: "String"},
		{Name: "constructor", DisplayName: "Constructor", Description: "Written time.NewTicker or time.NewTimer expression.", Type: "String"},
		{Name: "variable", DisplayName: "Variable", Description: "Fresh local result variable, when present.", Type: "String"},
		{Name: "eligible", DisplayName: "Eligible", Description: "Whether a deferred Stop can be added for this function-owned resource.", Type: "Boolean"},
		{Name: "reason", DisplayName: "Reason", Description: "Why the resource is held or already has explicit cleanup; empty for an eligible local resource.", Type: "String"},
	})

type timerRef struct {
	id     *java.Identifier
	cursor *visitor.Cursor
}
type timerSite struct {
	call   *java.MethodInvocation
	cursor *visitor.Cursor
}
type timerInventory struct {
	visitor.GoVisitor
	refs         []timerRef
	calls        []timerSite
	declarations map[*java.JavaTypeVariable]int
	gotoOwners   map[uuid.UUID]bool
}

func (v *timerInventory) PreVisit(t java.Tree, p any) java.Tree {
	switch n := t.(type) {
	case *golang.Goto:
		if v.gotoOwners == nil {
			v.gotoOwners = make(map[uuid.UUID]bool)
		}
		v.gotoOwners[timerOwner(v.Cursor())] = true
	case *java.Identifier:
		v.refs = append(v.refs, timerRef{n, v.Cursor()})
	case *java.MethodInvocation:
		if n.Name != nil && (n.Name.Name == "NewTicker" || n.Name.Name == "NewTimer") {
			owner, resolved := declaringType(n)
			candidate := resolved && owner == "time"
			if !resolved && n.Select != nil {
				if id, ok := n.Select.Element.(*java.Identifier); ok {
					candidate = matcher.IsOfClassType(id.Type, "time") && id.FieldType == nil
				}
			}
			if candidate {
				v.calls = append(v.calls, timerSite{n, v.Cursor()})
			}
		}
	}
	return t
}
func (v *timerInventory) declare(e java.Expression) {
	if id, ok := e.(*java.Identifier); ok && id.FieldType != nil {
		v.declarations[id.FieldType]++
	}
}
func (v *timerInventory) VisitAssignment(a *java.Assignment, p any) java.J {
	if java.FindMarker[golang.ShortVarDecl](a.Markers) != nil {
		v.declare(a.Variable)
	}
	return v.GoVisitor.VisitAssignment(a, p)
}
func (v *timerInventory) VisitMultiAssignment(a *golang.MultiAssignment, p any) java.J {
	if java.FindMarker[golang.ShortVarDecl](a.Markers) != nil {
		for _, rp := range a.Variables {
			v.declare(rp.Element)
		}
	}
	return v.GoVisitor.VisitMultiAssignment(a, p)
}
func (v *timerInventory) VisitVariableDeclarator(n *java.VariableDeclarator, p any) java.J {
	v.declare(n.Name)
	return v.GoVisitor.VisitVariableDeclarator(n, p)
}
func timerOwner(c *visitor.Cursor) uuid.UUID {
	for ; c != nil; c = c.Parent() {
		if m, ok := c.Value().(*java.MethodDeclaration); ok {
			return m.ID
		}
	}
	return uuid.Nil
}
func timerWithin(c *visitor.Cursor, id uuid.UUID) bool {
	for ; c != nil; c = c.Parent() {
		if t, ok := c.Value().(interface{ GetID() uuid.UUID }); ok && t.GetID() == id {
			return true
		}
	}
	return false
}
func timerValueRef(r timerRef) bool {
	if r.cursor.Parent() == nil {
		return false
	}
	switch n := r.cursor.Parent().Value().(type) {
	case *java.MethodInvocation:
		return n.Name != r.id
	case *java.FieldAccess:
		return n.Name.Element != r.id
	case *java.MethodDeclaration:
		return n.Name != r.id
	case *java.Import:
		return false
	}
	return true
}

type timerPlan struct {
	site      timerSite
	statement java.Statement
	variable  *java.Identifier
	reason    string
}

func (p *timerPlan) inspect(inv *timerInventory) string {
	call, c := p.site.call, p.site.cursor
	owner, typed := declaringType(call)
	if !typed || owner != "time" {
		return "constructor attribution unavailable"
	}
	if c.Parent() == nil {
		return "result is not a fresh local declaration"
	}
	switch a := c.Parent().Value().(type) {
	case *java.Assignment:
		if java.FindMarker[golang.ShortVarDecl](a.Markers) == nil || a.Value.Element != call {
			return "result is not a fresh local declaration"
		}
		p.statement = a
		p.variable, _ = a.Variable.(*java.Identifier)
	case *golang.MultiAssignment:
		if java.FindMarker[golang.ShortVarDecl](a.Markers) == nil || len(a.Variables) != 1 || len(a.Values) != 1 || a.Values[0].Element != call {
			return "result is not a fresh local declaration"
		}
		p.statement = a
		p.variable, _ = a.Variables[0].Element.(*java.Identifier)
	default:
		return "result is not a fresh local declaration"
	}
	if c.Parent().Parent() == nil {
		return "declaration is not a block statement"
	}
	if _, ok := c.Parent().Parent().Value().(*java.Block); !ok {
		return "declaration is not a block statement"
	}
	id := p.variable
	if id == nil || id.Name == "_" || id.FieldType == nil {
		return "local binding attribution unavailable"
	}
	ownerID := timerOwner(c)
	if ownerID == uuid.Nil {
		return "resource is not function-local"
	}
	if _, ok := id.FieldType.Owner.(*java.JavaTypeMethod); !ok {
		return "resource is not function-local"
	}
	typ := "time." + strings.TrimPrefix(call.Name.Name, "New")
	if !matcher.IsOfClassType(id.Type, typ) || !matcher.IsSameGoType(id.Type, id.FieldType.Type) {
		return "resource type attribution unavailable"
	}
	if inv.declarations[id.FieldType] != 1 {
		return "local binding is reused or ambiguous"
	}
	// Goto may re-enter an acquisition block without a syntactic loop. Until
	// target reachability is proven, do not register another defer each time.
	if inv.gotoOwners[ownerID] {
		return "function contains goto; acquisition may repeat"
	}
	for a := c.Parent(); a != nil; a = a.Parent() {
		if _, ok := a.Value().(*java.MethodDeclaration); ok {
			break
		}
		switch a.Value().(type) {
		case *java.ForLoop, *java.ForEachLoop:
			return "acquisition in a loop would accumulate deferred stops"
		}
	}
	cleanup := false
	for refIndex, r := range inv.refs {
		if !timerValueRef(r) || r.id.Name != id.Name || !timerWithin(r.cursor, ownerID) {
			continue
		}
		if r.id.FieldType == nil {
			return "same-name reference has missing binding attribution"
		}
		if r.id.FieldType != id.FieldType {
			if inv.declarations[r.id.FieldType] == 0 {
				return "same-name reference has no shared local declaration"
			}
			continue
		}
		if !matcher.IsSameGoType(r.id.Type, id.Type) {
			return "binding and identifier types are inconsistent"
		}
		if r.id.ID == id.ID {
			continue
		}
		if timerOwner(r.cursor) != ownerID {
			return "resource is captured by another function"
		}
		for a := r.cursor; a != nil; a = a.Parent() {
			if t, ok := a.Value().(*java.MethodDeclaration); ok && t.ID == ownerID {
				break
			}
			if _, ok := a.Value().(*golang.GoStmt); ok {
				return "resource is used asynchronously"
			}
		}
		parent := r.cursor.Parent()
		switch n := parent.Value().(type) {
		case *java.Assignment:
			blank, ok := n.Variable.(*java.Identifier)
			if !ok || blank.Name != "_" || n.Value.Element != r.id {
				return "resource is assigned, aliased or escapes"
			}
		case *java.MethodInvocation:
			if n.Select == nil || n.Select.Element != r.id || n.Name == nil || n.MethodType == nil || !matcher.IsOfClassType(n.MethodType.DeclaringType, typ) {
				return "resource is passed to another call"
			}
			switch n.Name.Name {
			case "Stop":
				cleanup = cleanup || p.stopCoversLifetime(r, refIndex, inv)
			case "Reset":
			default:
				return "resource method use requires review"
			}
		case *java.FieldAccess:
			if n.Target != r.id || n.Name.Element.Name != "C" || parent.Parent() == nil {
				return "resource field use requires review"
			}
			switch use := parent.Parent().Value().(type) {
			case *golang.Unary:
				if use.Operator.Element != golang.Receive || use.Expression != n {
					return "channel escapes local receiving"
				}
			case *java.ForEachControl:
				if use.Iterable.Element != n {
					return "channel escapes local receiving"
				}
			default:
				return "channel escapes local receiving"
			}
		default:
			return "resource is returned, captured, aliased or otherwise escapes"
		}
	}
	if cleanup {
		return "explicit Stop already manages this resource"
	}
	return ""
}

// A Stop inside a branch does not cover the other path. A later defer can also
// be bypassed by a return or panic before it is registered. Recognize only a
// directly reached Stop in the acquisition block, with inert discards, receives
// from this resource in between. A plain Stop
// must be the final use; a defer registered here covers later Reset calls too.
func (p *timerPlan) stopCoversLifetime(ref timerRef, refIndex int, inv *timerInventory) bool {
	callCursor := ref.cursor.Parent()
	statementCursor := callCursor
	deferred := false
	if callCursor.Parent() != nil {
		if _, ok := callCursor.Parent().Value().(*golang.Defer); ok {
			statementCursor = callCursor.Parent()
			deferred = true
		}
	}
	if statementCursor.Parent() == nil {
		return false
	}
	block, ok := statementCursor.Parent().Value().(*java.Block)
	if !ok {
		return false
	}
	acquisitionBlock := p.site.cursor.Parent().Parent().Value().(*java.Block)
	if block.ID != acquisitionBlock.ID {
		return false
	}
	statement, ok := statementCursor.Value().(java.Statement)
	if !ok {
		return false
	}
	if !deferred {
		for _, later := range inv.refs[refIndex+1:] {
			if timerValueRef(later) && later.id.FieldType == p.variable.FieldType {
				return false
			}
		}
	}
	acquired := false
	for _, rp := range block.Statements {
		if rp.Element.GetID() == p.statement.GetID() {
			acquired = true
			continue
		}
		if !acquired {
			continue
		}
		if rp.Element.GetID() == statement.GetID() {
			return true
		}
		switch n := rp.Element.(type) {
		case *java.Assignment:
			blank, ok := n.Variable.(*java.Identifier)
			value, valueOK := n.Value.Element.(*java.Identifier)
			if !ok || blank.Name != "_" || !valueOK || value.FieldType != p.variable.FieldType {
				return false
			}
		case *golang.Unary:
			field, ok := n.Expression.(*java.FieldAccess)
			if !ok || n.Operator.Element != golang.Receive || field.Name.Element.Name != "C" {
				return false
			}
			id, ok := field.Target.(*java.Identifier)
			if !ok || id.FieldType != p.variable.FieldType {
				return false
			}
		default:
			return false
		}
	}
	return false
}

func timerPlans(cu *golang.CompilationUnit, kind string) []*timerPlan {
	inv := &timerInventory{declarations: map[*java.JavaTypeVariable]int{}}
	visitor.Init(inv).Visit(cu, nil)
	var plans []*timerPlan
	for _, site := range inv.calls {
		if kind != "" && site.call.Name.Name != "New"+kind {
			continue
		}
		plan := &timerPlan{site: site}
		plan.reason = plan.inspect(inv)
		if strings.Contains("/"+strings.ReplaceAll(cu.SourcePath, "\\", "/"), "/vendor/") {
			plan.reason = "vendored dependency"
		}
		plans = append(plans, plan)
	}
	return plans
}

type timerCleanupVisitor struct {
	visitor.GoVisitor
	kind  string
	audit bool
}

func (v *timerCleanupVisitor) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	plans := timerPlans(cu, v.kind)
	eligible := map[uuid.UUID]*timerPlan{}
	for _, plan := range plans {
		name := ""
		if plan.variable != nil {
			name = plan.variable.Name
		}
		if ctx, ok := p.(*recipe.ExecutionContext); ok {
			TimerCleanupTable.InsertRow(ctx, TimerCleanupRow{cu.SourcePath, strings.TrimSpace(printer.Print(plan.site.call)), name, plan.reason == "", plan.reason})
		}
		if plan.reason == "" && !v.audit {
			eligible[plan.statement.GetID()] = plan
		}
	}
	if len(eligible) == 0 {
		return cu
	}
	return visitor.Init(&timerInsertVisitor{plans: eligible}).Visit(cu, p).(java.J)
}

type timerInsertVisitor struct {
	visitor.GoVisitor
	plans map[uuid.UUID]*timerPlan
}

func (v *timerInsertVisitor) VisitBlock(block *java.Block, p any) java.J {
	block = v.GoVisitor.VisitBlock(block, p).(*java.Block)
	var result []java.RightPadded[java.Statement]
	changed := false
	for _, rp := range block.Statements {
		result = append(result, rp)
		if plan := v.plans[rp.Element.GetID()]; plan != nil {
			a := acquisition{varName: plan.variable.Name, varType: plan.variable.Type, call: plan.site.call}
			d := buildDeferMethodCall(a, "Stop", rp.Element)
			call := d.Expr.(*java.MethodInvocation)
			call.Select.Element.(*java.Identifier).FieldType = plan.variable.FieldType
			call.Name.Type = call.MethodType
			added := java.RightPadded[java.Statement]{Element: d}
			if java.FindMarker[golang.Semicolon](rp.Markers) != nil {
				d.Prefix = java.SingleSpace
				added.Markers = java.MakeMarkers(uuid.New(), []java.Marker{golang.NewSemicolon()})
			}
			result = append(result, added)
			changed = true
		}
	}
	if !changed {
		return block
	}
	return block.WithStatements(result)
}
