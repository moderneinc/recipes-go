/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style

import (
	"go/token"
	"go/types"
	"path"
	"strings"

	"github.com/google/uuid"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// This is a may-share analysis, not an execution-order analysis. Copies and
// Clone retain the source's InsecureSkipVerify setting, so a callback on either
// side must hold the originating literal. Joins, loops and repeated calls may
// overapproximate sharing. Never substitute spelling or structural type equality
// for compiler variable/function binding identity: shadowed locals are distinct.
// Unknown consumers are holds, not evidence that a config has no callback.
type tlsConfigProvenance struct {
	nodes      map[any]*tlsFlowNode
	declared   map[*java.JavaTypeVariable]bool
	referenced map[*java.JavaTypeVariable]string
	functions  map[*java.JavaTypeMethod]*tlsFunction
	calls      []tlsCall
	escaped    map[*java.JavaTypeMethod]bool
	candidates map[uuid.UUID]*tlsFlowNode
	packages   map[string][]*tlsFlowNode
	incomplete map[string]string
	typeEdges  map[java.JavaType][]java.JavaType
	callbacks  []tlsCallbackAccess
	holds      map[uuid.UUID]string // absent: not scanned; empty: proven callback-free
}

func newTlsConfigProvenance() *tlsConfigProvenance {
	return &tlsConfigProvenance{
		nodes:      map[any]*tlsFlowNode{},
		declared:   map[*java.JavaTypeVariable]bool{},
		referenced: map[*java.JavaTypeVariable]string{},
		functions:  map[*java.JavaTypeMethod]*tlsFunction{},
		escaped:    map[*java.JavaTypeMethod]bool{},
		candidates: map[uuid.UUID]*tlsFlowNode{},
		packages:   map[string][]*tlsFlowNode{},
		incomplete: map[string]string{},
		typeEdges:  map[java.JavaType][]java.JavaType{},
	}
}

type tlsFlowNode struct {
	edges  []*tlsFlowNode
	reason string
}
type tlsFunction struct {
	body       bool
	parameters []*tlsFlowNode
	result     *tlsFlowNode
	locals     []*tlsFlowNode
	uncertain  string
}
type tlsCall struct {
	method   *java.JavaTypeMethod
	receiver *tlsFlowNode
	args     []*tlsFlowNode
	result   *tlsFlowNode
}
type tlsCallbackAccess struct {
	types  []java.JavaType
	target *tlsFlowNode
	reason string
}
type tlsFlow struct {
	visitor.GoVisitor
	*tlsConfigProvenance
	pkg      string
	imports  map[string]bool
	function *tlsFunction
}

func (a *tlsConfigProvenance) resolve() {
	if a.holds != nil {
		return
	}
	f := &tlsFlow{tlsConfigProvenance: a}
	configTypes := map[java.JavaType]bool{}
	types := []java.JavaType{}
	for t := range a.typeEdges {
		if isTlsConfigurationType(t) {
			configTypes[t] = true
			types = append(types, t)
		}
	}
	for i := 0; i < len(types); i++ {
		for _, t := range a.typeEdges[types[i]] {
			if !configTypes[t] {
				configTypes[t] = true
				types = append(types, t)
			}
		}
	}
	for _, access := range a.callbacks {
		for _, t := range access.types {
			if configTypes[t] || isTlsConfigurationType(t) {
				f.hold(access.target, access.reason)
				break
			}
		}
	}
	// Resolve calls only after all files have contributed declarations. The
	// accumulator retains graph edges, compiler bindings and tree IDs, never LSTs.
	for _, call := range a.calls {
		fn := a.functions[call.method]
		if fn != nil && fn.body && call.receiver == nil && len(fn.parameters) == len(call.args) {
			f.link(call.result, fn.result)
			for i, arg := range call.args {
				f.link(arg, fn.parameters[i])
			}
		} else {
			f.hold(call.result, "call result has unknown configuration provenance")
			f.hold(call.receiver, "configuration receiver escapes to an unanalyzed call")
			for _, arg := range call.args {
				f.hold(arg, "configuration argument escapes to an unanalyzed call")
			}
		}
	}
	for mt, fn := range a.functions {
		if a.escaped[mt] {
			f.hold(fn.result, "function value escapes direct call analysis")
			for _, arg := range fn.parameters {
				f.hold(arg, "function value escapes direct call analysis")
			}
		}
		if fn.uncertain != "" {
			for _, n := range fn.locals {
				f.hold(n, fn.uncertain)
			}
		}
	}
	for binding, pkg := range a.referenced {
		if !a.declared[binding] {
			f.hold(f.node(binding), "variable binding has no loaded declaration")
			if tlsMayCarryConfig(binding.Type, map[java.JavaType]bool{}) {
				a.incomplete[pkg] = "configuration reference has no loaded binding declaration"
			}
		}
	}
	for pkg, reason := range a.incomplete {
		for _, n := range a.packages[pkg] {
			f.hold(n, reason)
		}
	}
	queue := []*tlsFlowNode{}
	for _, n := range a.nodes {
		if n.reason != "" {
			queue = append(queue, n)
		}
	}
	for i := 0; i < len(queue); i++ {
		for _, next := range queue[i].edges {
			if next.reason == "" || next.reason > queue[i].reason {
				next.reason = queue[i].reason
				queue = append(queue, next)
			}
		}
	}
	a.holds = map[uuid.UUID]string{}
	for id, n := range a.candidates {
		a.holds[id] = n.reason
	}
	// Only the plan survives into editing; release the analysis graph.
	a.nodes, a.functions, a.calls, a.escaped = nil, nil, nil, nil
	a.candidates, a.packages, a.incomplete = nil, nil, nil
	a.declared, a.referenced = nil, nil
	a.typeEdges, a.callbacks = nil, nil
}
func (f *tlsFlow) node(key any) *tlsFlowNode {
	if key == nil {
		return nil
	}
	if n := f.nodes[key]; n != nil {
		return n
	}
	n := &tlsFlowNode{}
	f.nodes[key] = n
	return n
}
func (f *tlsFlow) link(a, b *tlsFlowNode) {
	if a != nil && b != nil && a != b {
		a.edges = append(a.edges, b)
		b.edges = append(b.edges, a)
	}
}
func (f *tlsFlow) hold(n *tlsFlowNode, reason string) {
	if n != nil && (n.reason == "" || n.reason > reason) {
		n.reason = reason
	}
}
func (f *tlsFlow) expr(e java.Expression) *tlsFlowNode {
	if e == nil {
		return nil
	}
	n := f.node(e.GetID())
	switch x := e.(type) {
	case *java.Identifier:
		if x.FieldType != nil && x.FieldType.FlagsBitMap&16 == 0 {
			f.link(n, f.node(x.FieldType))

		}
	case *golang.Unary:
		f.link(n, f.expr(x.Expression))
		if field, ok := tlsUnwrapParentheses(x.Expression).(*java.FieldAccess); ok && x.Operator.Element == golang.AddressOf {
			f.callbackAccess(field, "address of verification callback escapes field-write analysis")
		}
	case *java.Parentheses:
		f.link(n, f.expr(x.Tree.Element))
	case *java.TypeCast:
		f.link(n, f.expr(x.Expr))
	case *golang.TypeAssertion:
		f.link(n, f.expr(x.Left.Element))
	case *java.ArrayAccess:
		f.link(n, f.expr(x.Indexed))
		// Map keys can carry configurations independently of the stored value.
		// Join the key with storage so later iteration cannot lose that flow.
		if x.Dimension != nil && tlsMayCarryConfig(matcher.TypeOfExpression(x.Dimension.Index.Element), map[java.JavaType]bool{}) {
			f.link(n, f.expr(x.Dimension.Index.Element))
		}
	case *golang.Slice:
		f.link(n, f.expr(x.Indexed))
	case *java.FieldAccess:
		// Aggregate storage is conservatively field-insensitive, but scalar reads
		// (ServerName, InsecureSkipVerify, etc.) do not expose the config itself.
		if tlsMayCarryConfig(x.Type, map[java.JavaType]bool{}) {
			f.link(n, f.expr(x.Target))
		}
	}
	return n
}
func tlsMayCarryConfig(t java.JavaType, seen map[java.JavaType]bool) bool {
	if t == nil {
		return true
	}
	if seen[t] {
		return false
	}
	seen[t] = true
	if isTlsConfigurationType(t) {
		return true
	}
	switch x := t.(type) {
	case *java.JavaTypeUnknown:
		return true
	case *java.JavaTypeParameterized:
		for _, arg := range x.TypeParameters {
			if tlsMayCarryConfig(arg, seen) {
				return true
			}
		}
		name := matcher.GetFullyQualifiedName(x.Type)
		if name == "map" && len(x.TypeParameters) == 2 || name == "chan" && len(x.TypeParameters) == 1 {
			return false
		}
		return tlsMayCarryConfig(x.Type, seen)
	case *java.JavaTypeGenericTypeVariable:
		return true
	case *java.JavaTypeArray:
		return tlsMayCarryConfig(x.ElemType, seen)
	case *java.JavaTypeClass:
		if x.Kind == "Interface" || x.FullyQualifiedName == "interface{}" || x.FullyQualifiedName == "any" {
			return true
		}
		if len(x.Members) == 0 {
			// Named containers and shallow structs have no underlying type here.
			// Only compiler-qualified basic types prove that no config is carried.
			if name, ok := types.Universe.Lookup(x.FullyQualifiedName).(*types.TypeName); ok {
				if _, basic := name.Type().Underlying().(*types.Basic); basic {
					return false
				}
			}
			return true
		}
		for _, field := range x.Members {
			if tlsMayCarryConfig(field.Type, seen) {
				return true
			}
		}
	case *java.JavaTypeShallowClass:
		return true
	}
	return false
}
func (f *tlsFlow) VisitCompilationUnit(c *golang.CompilationUnit, p any) java.J {
	f.imports = map[string]bool{}
	if c.Imports != nil {
		for _, imp := range c.Imports.Elements {
			f.imports[imp.Element.Path()] = true
		}
	}
	f.pkg = path.Dir(strings.ReplaceAll(c.SourcePath, "\\", "/"))
	if c.PackageDecl != nil && c.PackageDecl.Element != nil {
		f.pkg += "\x00" + c.PackageDecl.Element.Name
	}
	return f.GoVisitor.VisitCompilationUnit(c, p)
}

func (f *tlsFlow) connectConfigTypes(a, b java.JavaType) {
	// Interfaces erase the concrete type; sharing an interface does not make
	// two implementations representations of the same configuration.
	if !tlsConcreteType(a) || !tlsConcreteType(b) {
		return
	}
	f.typeEdges[a] = append(f.typeEdges[a], b)
	f.typeEdges[b] = append(f.typeEdges[b], a)
}

func tlsConcreteType(t java.JavaType) bool {
	switch x := t.(type) {
	case *java.JavaTypeClass:
		return x.Kind != "Interface"
	case *java.JavaTypeParameterized:
		return tlsConcreteType(x.Type)
	case *java.JavaTypeShallowClass:
		return isTlsConfigurationType(t)
	}
	return false
}

func (f *tlsFlow) VisitTypeDecl(d *golang.TypeDecl, p any) java.J {
	if d.Name != nil && d.Definition != nil {
		f.connectConfigTypes(d.Name.Type, matcher.TypeOfExpression(d.Definition))
	}
	return f.GoVisitor.VisitTypeDecl(d, p)
}

func (f *tlsFlow) VisitTypeCast(c *java.TypeCast, p any) java.J {
	var target java.JavaType
	if c.Clazz != nil {
		target = matcher.TypeOfExpression(c.Clazz.Tree.Element)
	}
	source := matcher.TypeOfExpression(c.Expr)
	if matcher.GetFullyQualifiedName(source) == "unsafe.Pointer" || matcher.GetFullyQualifiedName(target) == "unsafe.Pointer" {
		f.hold(f.expr(c), "configuration crosses an unsafe pointer conversion")
	} else if tlsUnresolvedConversionType(source) || tlsUnresolvedConversionType(target) {
		f.hold(f.expr(c), "conversion has incomplete configuration type attribution")
	} else {
		f.connectConfigTypes(source, target)
	}
	return f.GoVisitor.VisitTypeCast(c, p)
}

func tlsUnresolvedConversionType(t java.JavaType) bool {
	if t == nil || java.IsUnknown(t) {
		return true
	}
	switch x := t.(type) {
	case *java.JavaTypeGenericTypeVariable:
		return true
	case *java.JavaTypeShallowClass:
		return !isTlsConfigurationType(t)
	case *java.JavaTypeParameterized:
		return tlsUnresolvedConversionType(x.Type)
	}
	return false
}

func (f *tlsFlow) callbackAccess(field *java.FieldAccess, reason string) {
	if field.Name.Element == nil || (field.Name.Element.Name != "VerifyConnection" && field.Name.Element.Name != "VerifyPeerCertificate") {
		return
	}
	types := []java.JavaType{matcher.TypeOfExpression(field.Target)}
	if binding := field.Name.Element.FieldType; binding != nil {
		types = append(types, binding.Owner)
	}
	switch target := tlsUnwrapParentheses(field.Target).(type) {
	case *java.Identifier:
		if target.FieldType != nil {
			types = append(types, target.FieldType.Type)
		}
	case *java.FieldAccess:
		if target.Name.Element != nil && target.Name.Element.FieldType != nil {
			types = append(types, target.Name.Element.FieldType.Type)
		}
	}
	target := f.expr(field.Target)
	knownOwner := false
	for _, t := range types {
		if t != nil && !java.IsUnknown(t) {
			knownOwner = true
			break
		}
	}
	if !knownOwner {
		f.hold(target, "verification callback owner has incomplete type attribution")
	}
	f.callbacks = append(f.callbacks, tlsCallbackAccess{types: types, target: target, reason: reason})
}
func (f *tlsFlow) VisitGoMethodDeclaration(m *golang.MethodDeclaration, p any) java.J {
	f.hold(f.node(m.Declaration.ID), "method result may escape through interface dispatch")
	for _, r := range m.Receiver.Elements {
		if vd, ok := r.Element.(*java.VariableDeclarations); ok {
			for _, v := range vd.Variables {
				f.hold(f.expr(v.Element.Name), "method receiver may escape through interface dispatch")
			}
		}
	}
	return f.GoVisitor.VisitGoMethodDeclaration(m, p)
}
func (f *tlsFlow) VisitMethodDeclaration(m *java.MethodDeclaration, p any) java.J {
	previous := f.function
	fn := &tlsFunction{body: m.Body != nil, result: f.node(m.ID)}
	for _, param := range m.Parameters.Elements {
		if vd, ok := param.Element.(*java.VariableDeclarations); ok {
			for _, v := range vd.Variables {
				fn.parameters = append(fn.parameters, f.expr(v.Element.Name))
			}
		}
	}
	if m.MethodType != nil && m.Name != nil && m.Name.Name != "" {
		f.functions[m.MethodType] = fn
	} else {
		fn.uncertain = "unresolved or anonymous function boundary"
		f.hold(fn.result, fn.uncertain)
	}
	f.function = fn
	if m.Name != nil && token.IsExported(m.Name.Name) {
		f.hold(fn.result, "configuration escapes through an exported function")
		for _, arg := range fn.parameters {
			f.hold(arg, "exported function parameter may carry custom verification")
		}
	}
	result := f.GoVisitor.VisitMethodDeclaration(m, p)
	if fn.uncertain != "" {
		for _, n := range fn.locals {
			f.hold(n, fn.uncertain)
		}
	}
	f.function = previous
	return result
}
func (f *tlsFlow) VisitComposite(c *golang.Composite, p any) java.J {
	n := f.expr(c)
	if isTlsConfigurationType(c.Type) {
		f.candidates[c.ID] = n
		f.packages[f.pkg] = append(f.packages[f.pkg], n)
		if hasCustomTlsVerifier(c) {
			f.hold(n, "custom verification callback in configuration literal")
		}
	} else {
		for _, e := range c.Elements.Elements {
			if kv, ok := e.Element.(*golang.KeyValue); ok {
				f.link(n, f.expr(kv.Value.Element))
				if !tlsCompositeFieldKey(c, kv.Key) {
					f.link(n, f.expr(kv.Key))
				}
			} else {
				f.link(n, f.expr(e.Element))
			}
		}
	}
	return f.GoVisitor.VisitComposite(c, p)
}

func tlsCompositeFieldKey(c *golang.Composite, key java.Expression) bool {
	id, ok := key.(*java.Identifier)
	if !ok {
		return false
	}
	t := c.Type
	if parameterized, ok := t.(*java.JavaTypeParameterized); ok {
		t = parameterized.Type
	}
	if class, ok := t.(*java.JavaTypeClass); ok {
		for _, field := range class.Members {
			if field.Name == id.Name {
				return true
			}
		}
	}
	return false
}
func (f *tlsFlow) assignment(lhs, rhs java.Expression) {
	if field, ok := tlsUnwrapParentheses(lhs).(*java.FieldAccess); ok && !isPredeclared(rhs, "nil") {
		f.callbackAccess(field, "custom verification callback assigned to configuration")
	}
	if field, ok := tlsUnwrapParentheses(lhs).(*java.FieldAccess); ok && isTlsCallbackField(field) {
		if !isPredeclared(rhs, "nil") {
			f.hold(f.expr(field.Target), "custom verification callback assigned to configuration")
			if id, ok := field.Target.(*java.Identifier); ok && id.FieldType == nil {
				f.incomplete[f.pkg] = "callback receiver has no compiler binding"
			}
		}
		return
	}
	f.link(f.expr(lhs), f.expr(rhs))
}
func (f *tlsFlow) VisitAssignment(a *java.Assignment, p any) java.J {
	if java.FindMarker[golang.ShortVarDecl](a.Markers) != nil {
		f.declare(a.Variable)
	}
	f.assignment(a.Variable, a.Value.Element)
	return f.GoVisitor.VisitAssignment(a, p)
}
func (f *tlsFlow) VisitMultiAssignment(a *golang.MultiAssignment, p any) java.J {
	if java.FindMarker[golang.ShortVarDecl](a.Markers) != nil {
		for _, v := range a.Variables {
			f.declare(v.Element)
		}
	}
	for i, lhs := range a.Variables {
		if len(a.Values) == len(a.Variables) {
			f.assignment(lhs.Element, a.Values[i].Element)
		} else {
			// A tuple joins all possible returned configurations; no positional proof
			// is inferred from a tuple whose elements are not separate LST nodes.
			for _, rhs := range a.Values {
				f.assignment(lhs.Element, rhs.Element)
			}
		}
	}
	return f.GoVisitor.VisitMultiAssignment(a, p)
}
func (f *tlsFlow) VisitVariableDeclarator(v *java.VariableDeclarator, p any) java.J {
	if v.Name != nil && v.Name.FieldType != nil {
		f.declared[v.Name.FieldType] = true
	}
	if v.Initializer != nil {
		f.assignment(v.Name, v.Initializer.Element)
	}
	if f.function == nil && v.Name != nil && token.IsExported(v.Name.Name) {
		f.hold(f.expr(v.Name), "configuration escapes through an exported variable")
	}
	return f.GoVisitor.VisitVariableDeclarator(v, p)
}
func (f *tlsFlow) VisitReturn(r *java.Return, p any) java.J {
	if f.function != nil {
		if r.Expression != nil {
			f.link(f.function.result, f.expr(r.Expression))
		} else {
			// Named results require tracking writes to each result binding. Until that
			// is modeled, hold configurations in this function, not the whole file.
			f.function.uncertain = "naked return has no explicit configuration provenance"
		}
	}
	return f.GoVisitor.VisitReturn(r, p)
}
func (f *tlsFlow) VisitGoReturn(r *golang.Return, p any) java.J {
	if f.function != nil {
		for _, e := range r.Expressions {
			f.link(f.function.result, f.expr(e.Element))
		}
	}
	return f.GoVisitor.VisitGoReturn(r, p)
}
func (f *tlsFlow) VisitMethodInvocation(m *java.MethodInvocation, p any) java.J {
	n := f.expr(m)
	if m.MethodType == nil {
		f.incomplete[f.pkg] = "call has no compiler binding"
	}
	if tlsConsumesConfiguration(m) {
		// These crypto/tls entry points retain/read or Clone the config, but
		// neither install verification callbacks nor expose a writable config
		// through their result (tls.Conn/listener keep that field private).
		return f.GoVisitor.VisitMethodInvocation(m, p)
	}
	if m.MethodType != nil && m.MethodType.Name == "Clone" && m.Select != nil && isTlsConfigurationType(matcher.TypeOfExpression(m.Select.Element)) && strings.TrimPrefix(matcher.DeclaringTypeFQN(m), "*") == "crypto/tls.Config" {
		f.link(n, f.expr(m.Select.Element))
	} else {
		call := tlsCall{method: m.MethodType, result: n}
		if m.Select != nil {
			call.receiver = f.expr(m.Select.Element)
		}
		for _, arg := range m.Arguments.Elements {
			call.args = append(call.args, f.expr(arg.Element))
		}
		f.calls = append(f.calls, call)
	}
	return f.GoVisitor.VisitMethodInvocation(m, p)
}
func (f *tlsFlow) VisitExpression(e java.Expression, p any) java.J {
	n := f.expr(e)
	if f.function != nil {
		f.function.locals = append(f.function.locals, n)
	}
	if id, ok := e.(*java.Identifier); ok {
		selectorName := false
		if parent := f.Cursor().Parent(); parent != nil {
			if fa, ok := parent.Value().(*java.FieldAccess); ok {
				selectorName = fa.Name.Element == id
			}
		}
		if !selectorName && id.FieldType != nil && id.FieldType.FlagsBitMap&16 == 0 {
			f.referenced[id.FieldType] = f.pkg
		}
		if tlsMayCarryConfig(id.Type, map[java.JavaType]bool{}) && id.FieldType == nil && !f.imports[matcher.GetFullyQualifiedName(id.Type)] && id.Name != "_" && id.Name != "" && !isPredeclared(id, id.Name) {
			// Type names have no variable binding, and are not value uses.
			parent := f.Cursor().Parent()
			isType := false
			if parent != nil {
				switch x := parent.Value().(type) {
				case *golang.CompilationUnit:
					isType = true
				case *golang.KeyValue:
					if outer := parent.Parent(); outer != nil && x.Key == id {
						if c, ok := outer.Value().(*golang.Composite); ok {
							isType = tlsCompositeFieldKey(c, id)
						}
					}
				case *golang.TypeDecl:
					isType = true
				case *golang.PointerType:
					isType = x.Elem == id
				case *golang.ArrayType:
					isType = x.ElementType == id
				case *java.ArrayType:
					isType = x.ElementType == id
				case *golang.MapType:
					isType = x.Key.Element == id || x.Value == id
				case *golang.Channel:
					isType = x.Value == id
				case *java.ParameterizedType, *java.TypeParameter, *golang.FuncType, *golang.Union, *golang.UnderlyingType:
					isType = true
				case *java.ControlParentheses:
					if outer := parent.Parent(); outer != nil {
						switch owner := outer.Value().(type) {
						case *java.TypeCast:
							isType = owner.Clazz == x
						case *golang.TypeAssertion:
							isType = owner.AssertedType == x
						}
					}
				case *golang.Composite:
					isType = x.TypeExpr == id
				case *java.FieldAccess:
					isType = x.Name.Element == id
				case *java.MethodInvocation:
					isType = x.Name == id
				case *java.VariableDeclarations:
					isType = x.TypeExpr == id
				case *java.MethodDeclaration:
					isType = x.ReturnType == id || x.Name == id
				}
			}
			if !isType {
				f.incomplete[f.pkg] = "configuration identifier has no compiler binding"
			}
		}
		if mt, ok := id.Type.(*java.JavaTypeMethod); ok {
			parent := f.Cursor().Parent()
			direct := false
			if parent != nil {
				switch x := parent.Value().(type) {
				case *java.MethodDeclaration:
					direct = x.Name == id
				case *java.MethodInvocation:
					direct = x.Name == id
				}
			}
			if !direct {
				f.escaped[mt] = true
			}
		}
	}
	if parent := f.Cursor().Parent(); parent != nil {
		switch x := parent.Value().(type) {
		case *golang.Composite, *golang.KeyValue, *java.VariableDeclarator, *java.VariableDeclarations,
			*java.Assignment, *golang.MultiAssignment, *java.Return, *golang.Return, *java.MethodInvocation,
			*java.Parentheses, *golang.Unary, *java.TypeCast, *golang.TypeAssertion, *java.FieldAccess,
			*java.ArrayAccess, *java.ArrayDimension, *golang.Slice, *java.MethodDeclaration, *java.ControlParentheses:
			// Handled by explicit flow rules, or is a type/field name rather than a value.
		case *java.Binary:
			// Comparison only observes values. Any other operation on a carrier is
			// deliberately outside this provenance model.
			if x.Operator.Element != java.Equal && x.Operator.Element != java.NotEqual {
				f.hold(n, "unsupported configuration operation")
			}
		default:
			f.hold(n, "configuration used in an unsupported context")
		}
	}
	return e
}

// TlsConfigurationHoldRow explains why an otherwise eligible literal was left
// unchanged. A hold describes missing proof, not a vulnerability or a verdict on
// the application's custom verifier.
type TlsConfigurationHoldRow struct{ SourcePath, ConfigurationID, Reason string }

var TlsConfigurationHolds = recipe.NewDataTable[TlsConfigurationHoldRow](
	"org.openrewrite.golang.codequality.EnforceTlsVerification$ConfigurationHolds",
	"TLS configuration provenance holds",
	"Attributed configurations with predeclared true that need review because custom verification is present or provenance is incomplete.",
	[]recipe.ColumnDescriptor{
		{Name: "sourcePath", DisplayName: "Source path", Description: "File containing the configuration literal.", Type: "String"},
		{Name: "configurationID", DisplayName: "Configuration ID", Description: "LST ID of the held configuration literal.", Type: "String"},
		{Name: "reason", DisplayName: "Reason", Description: "Conservative reason that built-in verification was not enabled.", Type: "String"},
	},
)

func (f *tlsFlow) declare(e java.Expression) {
	if id, ok := e.(*java.Identifier); ok && id.FieldType != nil {
		f.declared[id.FieldType] = true
	}
}

func tlsConsumesConfiguration(m *java.MethodInvocation) bool {
	if m.MethodType == nil || matcher.DeclaringTypeFQN(m) != "crypto/tls" {
		return false
	}
	switch m.MethodType.Name {
	case "Client", "Server", "Dial", "DialWithDialer", "Listen", "NewListener":
		return true
	}
	return false
}

func tlsUnwrapParentheses(e java.Expression) java.Expression {
	for {
		p, ok := e.(*java.Parentheses)
		if !ok {
			return e
		}
		e = p.Tree.Element
	}
}

func isTlsCallbackField(field *java.FieldAccess) bool {
	if field.Name.Element == nil {
		return false
	}
	name := field.Name.Element.Name
	if name != "VerifyConnection" && name != "VerifyPeerCertificate" {
		return false
	}
	if binding := field.Name.Element.FieldType; binding != nil && isTlsConfigurationType(binding.Owner) {
		return true
	}
	target := tlsUnwrapParentheses(field.Target)
	if isTlsConfigurationType(matcher.TypeOfExpression(target)) {
		return true
	}
	// A receiver's expression type can be missing while its compiler binding
	// still proves the type. Field spelling alone never establishes identity.
	switch x := target.(type) {
	case *java.Identifier:
		return x.FieldType != nil && isTlsConfigurationType(x.FieldType.Type)
	case *java.FieldAccess:
		return x.Name.Element != nil && x.Name.Element.FieldType != nil && isTlsConfigurationType(x.Name.Element.FieldType.Type)
	}
	return false
}
