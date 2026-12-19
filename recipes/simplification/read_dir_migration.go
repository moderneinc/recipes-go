/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package simplification

import (
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/moderneinc/recipes-go/recipes/internal/lstutil"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/template"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

type readDirAcc struct {
	modules  map[string]string
	packages map[string]map[string]bool
}

func newReadDirAcc() *readDirAcc {
	return &readDirAcc{modules: map[string]string{}, packages: map[string]map[string]bool{}}
}

type readDirScanner struct {
	visitor.GoVisitor
	acc *readDirAcc
}

func (v *readDirScanner) VisitGoMod(gm *golang.GoMod, p any) java.Tree {
	version := ""
	for _, rp := range gm.Statements {
		if d, ok := rp.Element.(*golang.GoModDirective); ok && d.Keyword == "go" && len(d.Values) == 1 {
			version = d.Values[0].Text
		}
	}
	v.acc.modules[path.Dir(strings.ReplaceAll(gm.SourcePath, "\\", "/"))] = version
	return gm
}

// Imports are file scoped, but their names must not conflict with package
// declarations in any scanned sibling, including same-package test files.
func readDirPackage(cu *golang.CompilationUnit) string {
	name := ""
	if cu.PackageDecl != nil {
		name = cu.PackageDecl.Element.Name
	}
	return path.Dir(strings.ReplaceAll(cu.SourcePath, "\\", "/")) + ":" + name
}
func (v *readDirScanner) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	key := readDirPackage(cu)
	names := v.acc.packages[key]
	if names == nil {
		names = map[string]bool{}
		v.acc.packages[key] = names
	}
	for _, statement := range cu.Statements {
		readDirPackageNames(statement.Element, names)
	}
	return cu
}
func readDirPackageNames(statement java.Statement, names map[string]bool) {
	switch n := statement.(type) {
	case *java.MethodDeclaration:
		if n.Name != nil {
			names[n.Name.Name] = true
		}
	case *java.VariableDeclarations:
		for _, variable := range n.Variables {
			names[variable.Element.Name.Name] = true
		}
	case *golang.TypeDecl:
		if n.Name != nil {
			names[n.Name.Name] = true
		}
		if n.Specs != nil {
			for _, spec := range n.Specs.Elements {
				readDirPackageNames(spec.Element, names)
			}
		}
	case *golang.DeclarationBlock:
		if n.Specs != nil {
			for _, spec := range n.Specs.Elements {
				readDirPackageNames(spec.Element, names)
			}
		}
	}
}

var readDirVersion = regexp.MustCompile(`^([0-9]+)\.([0-9]+)(?:\.[0-9]+)?$`)

func (a *readDirAcc) version(file string) (string, string) {
	file = strings.ReplaceAll(file, "\\", "/")
	best := ""
	for dir := range a.modules {
		if (dir == "." || strings.HasPrefix(file, dir+"/")) && (best == "" || len(dir) > len(best)) {
			best = dir
		}
	}
	version, ok := a.modules[best]
	m := readDirVersion.FindStringSubmatch(version)
	if !ok || m == nil {
		return version, "module Go version unavailable"
	}
	major, e1 := strconv.Atoi(m[1])
	minor, e2 := strconv.Atoi(m[2])
	if e1 != nil || e2 != nil {
		return version, "module Go version unavailable"
	}
	if major != 1 {
		return version, "module Go major version unsupported"
	}
	if minor < 16 {
		return version, "module targets Go before 1.16"
	}
	return version, ""
}

type readDirRef struct {
	id     *java.Identifier
	cursor *visitor.Cursor
}
type readDirCall struct {
	call   *java.MethodInvocation
	cursor *visitor.Cursor
}
type readDirInventory struct {
	visitor.GoVisitor
	allRefs      []readDirRef
	refs         map[*java.JavaTypeVariable][]readDirRef
	declarations map[*java.JavaTypeVariable]map[uuid.UUID]bool
	calls        []readDirCall
	names        map[string]bool
	boundNames   map[string]bool
}

func (v *readDirInventory) PreVisit(t java.Tree, p any) java.Tree {
	switch n := t.(type) {
	case *java.Identifier:
		v.names[n.Name] = true
		// Import declarations introduce the package qualifier itself. Other
		// same-name identifiers must resolve to that package to permit reuse;
		// this includes implicit type parameters in generic method receivers.
		_, importName := v.Cursor().Parent().Value().(*java.Import)
		if !importName && (n.FieldType != nil || !matcher.IsOfClassType(n.Type, "os")) {
			v.boundNames[n.Name] = true
		}
		v.allRefs = append(v.allRefs, readDirRef{n, v.Cursor()})
		if n.FieldType != nil {
			v.refs[n.FieldType] = append(v.refs[n.FieldType], readDirRef{n, v.Cursor()})
		}
	case *java.MethodInvocation:
		if typedReadDir(n) || readDirUnattributedSelector(n) {
			v.calls = append(v.calls, readDirCall{n, v.Cursor()})
		}
	}
	return t
}
func (v *readDirInventory) declare(id *java.Identifier) {
	if id == nil || id.FieldType == nil || id.Name == "_" {
		return
	}
	if v.declarations[id.FieldType] == nil {
		v.declarations[id.FieldType] = map[uuid.UUID]bool{}
	}
	v.declarations[id.FieldType][id.ID] = true
}
func (v *readDirInventory) VisitMultiAssignment(n *golang.MultiAssignment, p any) java.J {
	if java.FindMarker[golang.ShortVarDecl](n.Markers) != nil {
		for _, rp := range n.Variables {
			if id, ok := rp.Element.(*java.Identifier); ok {
				v.declare(id)
			}
		}
	}
	return v.GoVisitor.VisitMultiAssignment(n, p)
}
func (v *readDirInventory) VisitAssignment(n *java.Assignment, p any) java.J {
	if java.FindMarker[golang.ShortVarDecl](n.Markers) != nil {
		if id, ok := n.Variable.(*java.Identifier); ok {
			v.declare(id)
		}
	}
	return v.GoVisitor.VisitAssignment(n, p)
}
func (v *readDirInventory) VisitVariableDeclarator(n *java.VariableDeclarator, p any) java.J {
	v.declare(n.Name)
	return v.GoVisitor.VisitVariableDeclarator(n, p)
}

var readDirMatcher = matcher.NewMethodMatcher("io/ioutil ReadDir(string)")

func typedReadDir(n *java.MethodInvocation) bool {
	return n.Name.Name == "ReadDir" && n.MethodType != nil && readDirMatcher.MatchesMethod(n.MethodType)
}

// A known imported package with an unresolved method is useful audit evidence,
// but cannot authorize a transformation.
func readDirUnattributedSelector(n *java.MethodInvocation) bool {
	if n.Name.Name != "ReadDir" || n.MethodType != nil || n.Select == nil {
		return false
	}
	id, ok := n.Select.Element.(*java.Identifier)
	return ok && id.FieldType == nil && matcher.IsOfClassType(id.Type, "io/ioutil")
}

type readDirPlan struct {
	call                       *java.MethodInvocation
	version, reason, qualifier string
	addImport                  bool
	uses                       int
	replacement                *java.MethodInvocation
	bindings                   map[*java.JavaTypeVariable]*java.JavaTypeVariable
	calls                      map[uuid.UUID]*java.JavaTypeMethod
	indexed                    map[uuid.UUID]java.JavaType
}

func readDirPlans(cu *golang.CompilationUnit, acc *readDirAcc) []*readDirPlan {
	inv := &readDirInventory{refs: map[*java.JavaTypeVariable][]readDirRef{}, declarations: map[*java.JavaTypeVariable]map[uuid.UUID]bool{}, names: map[string]bool{}, boundNames: map[string]bool{}}
	visitor.Init(inv).Visit(cu, nil)
	for name := range acc.packages[readDirPackage(cu)] {
		inv.names[name] = true
	}
	plans := make([]*readDirPlan, 0, len(inv.calls))
	for _, site := range inv.calls {
		p := &readDirPlan{call: site.call, bindings: map[*java.JavaTypeVariable]*java.JavaTypeVariable{}, calls: map[uuid.UUID]*java.JavaTypeMethod{}, indexed: map[uuid.UUID]java.JavaType{}}
		p.version, p.reason = acc.version(cu.SourcePath)
		// Usage is examined even for an old module, so the audit describes the next migration step too.
		usageReason := p.inspect(site, inv, cu)
		if usageReason != "" {
			p.reason = usageReason
		}
		if strings.Contains("/"+strings.ReplaceAll(cu.SourcePath, "\\", "/"), "/vendor/") {
			p.reason = "vendored dependency"
		}
		plans = append(plans, p)
	}
	return plans
}
func (p *readDirPlan) inspect(site readDirCall, inv *readDirInventory, cu *golang.CompilationUnit) string {
	if !typedReadDir(site.call) {
		return "callee method attribution unavailable"
	}
	if site.cursor.Parent() == nil {
		return "result binding unavailable"
	}
	assignment, ok := site.cursor.Parent().Value().(*golang.MultiAssignment)
	if !ok || java.FindMarker[golang.ShortVarDecl](assignment.Markers) == nil || len(assignment.Variables) != 2 || len(assignment.Values) != 1 || assignment.Values[0].Element != site.call {
		return "result is not a fresh two-variable short declaration"
	}
	result, ok := assignment.Variables[0].Element.(*java.Identifier)
	if !ok || result.Name == "_" || result.FieldType == nil {
		return "result binding unavailable"
	}
	errorID, ok := assignment.Variables[1].Element.(*java.Identifier)
	if !ok || errorID.Name == "_" || errorID.FieldType == nil {
		return "error result must be checked before observing entries"
	}
	if reason := inv.bindingCoverage(result.FieldType, site.cursor); reason != "" {
		return reason
	}
	if len(inv.declarations[result.FieldType]) != 1 {
		return "result binding is reused or ambiguous"
	}
	originalArray, ok := result.FieldType.Type.(*java.JavaTypeArray)
	if !ok || !matcher.IsOfClassType(originalArray.ElemType, "io/fs.FileInfo") {
		return "result FileInfo attribution unavailable"
	}
	guard := readDirErrorGuard(site.cursor.Parent(), assignment, errorID.FieldType)
	if guard == nil {
		return "error result must immediately return on failure before observing entries"
	}
	if len(site.call.Arguments.Elements) != 1 {
		return "call argument structure cannot be migrated"
	}
	values := template.NewMatchResult().Bind(rdirName, site.call.Arguments.Elements[0].Element)
	replacement, ok := readDirTemplate.Instantiate(values).(*java.MethodInvocation)
	if !ok || replacement.MethodType == nil {
		return "replacement attribution unavailable"
	}
	tuple, ok := replacement.MethodType.ReturnType.(*java.JavaTypeParameterized)
	if !ok || len(tuple.TypeParameters) != 2 {
		return "replacement result attribution unavailable"
	}
	array, ok := tuple.TypeParameters[0].(*java.JavaTypeArray)
	if !ok || !matcher.IsOfClassType(array.ElemType, "io/fs.DirEntry") {
		return "replacement DirEntry attribution unavailable"
	}
	p.replacement = replacement
	p.rebind(result.FieldType, array)
	for _, ref := range inv.refs[result.FieldType] {
		if ref.id.ID == result.ID {
			continue
		}
		if readDirWithin(ref.cursor, guard.ID) {
			return "entries are observed on the error path"
		}
		parent := ref.cursor.Parent()
		if parent == nil {
			return "result use unavailable"
		}
		switch n := parent.Value().(type) {
		case *java.MethodInvocation:
			if !readDirBuiltin(n, "len") || len(n.Arguments.Elements) != 1 || n.Arguments.Elements[0].Element != ref.id {
				return "result escapes or requires FileInfo"
			}
			mt := *n.MethodType
			mt.ParameterTypes = append([]java.JavaType(nil), mt.ParameterTypes...)
			if len(mt.ParameterTypes) != 1 {
				return "len attribution unavailable"
			}
			mt.ParameterTypes[0] = array
			p.calls[n.ID] = &mt
			p.uses++
		case *java.ForEachControl:
			if n.Iterable.Element != ref.id {
				return "result is written or escapes"
			}
			if reason := p.rangeVariables(n, inv, array.ElemType); reason != "" {
				return reason
			}
			p.uses++
		case *java.ArrayAccess:
			if n.Indexed != ref.id {
				return "result is written or escapes"
			}
			if reason := p.elementCall(parent, n, array.ElemType); reason != "" {
				return reason
			}
			p.indexed[n.ID] = array.ElemType
			p.uses++
		case *java.Assignment:
			if !readDirDiscard(n, ref.id) {
				return "result is written or escapes"
			}
		default:
			return "result escapes or requires FileInfo"
		}
	}
	qualifier, add, reason := readDirQualifier(cu, inv)
	if reason != "" {
		return reason
	}
	p.qualifier, p.addImport = qualifier, add
	return ""
}
func (p *readDirPlan) rebind(old *java.JavaTypeVariable, t java.JavaType) {
	copy := *old
	copy.Type = t
	p.bindings[old] = &copy
}
func (p *readDirPlan) rangeVariables(control *java.ForEachControl, inv *readDirInventory, entryType java.JavaType) string {
	switch n := control.Variable.Element.(type) {
	case *java.Empty:
		return ""
	case *java.Assignment:
		// A one-variable range only binds the integer index, whose type is unchanged.
		if java.FindMarker[golang.ShortVarDecl](n.Markers) == nil {
			return "range assigns to existing variables"
		}
		return ""
	case *golang.MultiAssignment:
		if java.FindMarker[golang.ShortVarDecl](n.Markers) == nil {
			return "range assigns to existing variables"
		}
		if len(n.Variables) < 2 {
			return ""
		}
		if len(n.Variables) != 2 {
			return "range binding structure unavailable"
		}
		element, ok := n.Variables[1].Element.(*java.Identifier)
		if !ok {
			return "range binding unavailable"
		}
		if element.Name == "_" {
			return ""
		}
		if element.FieldType == nil || len(inv.declarations[element.FieldType]) != 1 {
			return "range binding is missing, reused or ambiguous"
		}
		if reason := inv.bindingCoverage(element.FieldType, inv.refs[element.FieldType][0].cursor); reason != "" {
			return reason
		}
		p.rebind(element.FieldType, entryType)
		for _, ref := range inv.refs[element.FieldType] {
			if ref.id.ID == element.ID {
				continue
			}
			if parent := ref.cursor.Parent(); parent != nil {
				if a, ok := parent.Value().(*java.Assignment); ok && readDirDiscard(a, ref.id) {
					continue
				}
			}
			if reason := p.elementCall(ref.cursor, ref.id, entryType); reason != "" {
				return reason
			}
		}
		return ""
	default:
		return "range binding structure unavailable"
	}
}
func (p *readDirPlan) elementCall(cursor *visitor.Cursor, element java.Expression, t java.JavaType) string {
	if cursor.Parent() == nil {
		return "entry use unavailable"
	}
	call, ok := cursor.Parent().Value().(*java.MethodInvocation)
	if !ok || call.Select == nil || call.Select.Element != element {
		return "entry escapes or requires FileInfo"
	}
	if !readDirNoArguments(call) {
		return "entry call arguments are not supported"
	}
	name := call.Name.Name
	if (name != "Name" && name != "IsDir") || call.MethodType == nil || !matcher.IsOfClassType(call.MethodType.DeclaringType, "io/fs.FileInfo") {
		return "entry metadata or method requires FileInfo"
	}
	method := lstutil.MethodOn(t, name)
	if method == nil {
		return "entry replacement method attribution unavailable"
	}
	p.calls[call.ID] = method
	p.uses++
	return ""
}
func readDirDiscard(a *java.Assignment, expr java.Expression) bool {
	id, ok := a.Variable.(*java.Identifier)
	return ok && id.Name == "_" && a.Value.Element == expr
}
func readDirBuiltin(call *java.MethodInvocation, name string) bool {
	return call.Name.Name == name && call.MethodType != nil && matcher.GetFullyQualifiedName(call.MethodType.DeclaringType) == "builtin"
}
func readDirWithin(cursor *visitor.Cursor, id uuid.UUID) bool {
	for c := cursor; c != nil; c = c.Parent() {
		if t, ok := c.Value().(interface{ GetID() uuid.UUID }); ok && t.GetID() == id {
			return true
		}
	}
	return false
}
func readDirNil(expr java.Expression) bool {
	id, ok := expr.(*java.Identifier)
	return ok && id.Name == "nil" && id.FieldType == nil && matcher.IsOfClassType(id.Type, "untyped nil")
}
func readDirErrorGuard(cursor *visitor.Cursor, assignment *golang.MultiAssignment, errorBinding *java.JavaTypeVariable) *java.If {
	if cursor.Parent() == nil {
		return nil
	}
	block, ok := cursor.Parent().Value().(*java.Block)
	if !ok {
		return nil
	}
	for i, rp := range block.Statements {
		if rp.Element != assignment {
			continue
		}
		if i+1 == len(block.Statements) {
			return nil
		}
		guard, ok := block.Statements[i+1].Element.(*java.If)
		if !ok || guard.ElsePart != nil || guard.Condition == nil {
			return nil
		}
		comparison, ok := guard.Condition.Tree.Element.(*java.Binary)
		if !ok || comparison.Operator.Element != java.NotEqual {
			return nil
		}
		left, right := comparison.Left, comparison.Right
		if readDirNil(left) {
			left, right = right, left
		}
		id, ok := left.(*java.Identifier)
		if !ok || id.FieldType != errorBinding || !readDirNil(right) {
			return nil
		}
		body, ok := guard.ThenPart.Element.(*java.Block)
		if !ok || len(body.Statements) != 1 {
			return nil
		}
		switch body.Statements[0].Element.(type) {
		case *java.Return, *golang.Return:
			return guard
		}
		return nil
	}
	return nil
}
func readDirQualifier(cu *golang.CompilationUnit, inv *readDirInventory) (string, bool, string) {
	if cu.Imports != nil {
		for _, rp := range cu.Imports.Elements {
			imp := rp.Element
			if imp.Path() == "io/ioutil" && imp.Alias != nil && imp.Alias.Element.Name == "." {
				return "", false, "dot import requires separate import-usage review"
			}
			if imp.Path() != "os" {
				continue
			}
			q := "os"
			if imp.Alias != nil {
				q = imp.Alias.Element.Name
			}
			if q == "." || q == "_" {
				return "", false, "dot or blank os import requires separate review"
			}
			if inv.boundNames[q] {
				return "", false, "existing os qualifier may be shadowed"
			}
			return q, false, ""
		}
	}
	q := "os"
	for n := 1; inv.names[q]; n++ {
		q = "rewriteos"
		if n > 1 {
			q += strconv.Itoa(n)
		}
	}
	return q, true, ""
}

// Do not treat a missing use-site binding as absence of a reference. Old or partial
// LSTs can retain a declaration's attribution while losing an identifier's binding.
func (v *readDirInventory) bindingCoverage(binding *java.JavaTypeVariable, at *visitor.Cursor) string {
	var owner uuid.UUID
	for c := at; c != nil; c = c.Parent() {
		if m, ok := c.Value().(*java.MethodDeclaration); ok {
			owner = m.ID
			break
		}
	}
	for _, ref := range v.allRefs {
		if ref.id.Name != binding.Name {
			continue
		}
		if owner != uuid.Nil && !readDirWithin(ref.cursor, owner) {
			continue
		}
		if !readDirValueIdentifier(ref) {
			continue
		}
		if ref.id.FieldType == nil {
			return "same-name reference has missing binding attribution"
		}
		if ref.id.FieldType != binding && len(v.declarations[ref.id.FieldType]) == 0 {
			if _, local := ref.id.FieldType.Owner.(*java.JavaTypeMethod); local && matcher.IsSameGoType(ref.id.FieldType.Type, binding.Type) {
				return "local reference has no shared declaration binding"
			}
		}
		if ref.id.FieldType == binding && !matcher.IsSameGoType(ref.id.Type, binding.Type) {
			return "binding and identifier types are inconsistent"
		}
	}
	return ""
}
func readDirValueIdentifier(ref readDirRef) bool {
	if ref.cursor.Parent() == nil {
		return false
	}
	switch p := ref.cursor.Parent().Value().(type) {
	case *java.MethodInvocation:
		return p.Name != ref.id
	case *java.FieldAccess:
		return p.Name.Element != ref.id
	case *java.MethodDeclaration:
		return p.Name != ref.id
	case *java.Import:
		return false
	}
	return true
}
func readDirNoArguments(call *java.MethodInvocation) bool {
	for _, a := range call.Arguments.Elements {
		if _, ok := a.Element.(*java.Empty); !ok {
			return false
		}
	}
	return true
}
