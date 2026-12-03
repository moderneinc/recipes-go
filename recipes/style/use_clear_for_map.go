/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package style

import (
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/template"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// FindMapRangeClear preserves its historical recipe ID while requiring proof
// that a range-delete loop and clear have the same effect.
type FindMapRangeClear struct{ recipe.ScanningBase }

func (r *FindMapRangeClear) Name() string {
	return "org.openrewrite.golang.codequality.FindMapRangeClear"
}
func (r *FindMapRangeClear) DisplayName() string {
	return "Replace equivalent map range-delete loops with clear"
}
func (r *FindMapRangeClear) Description() string {
	return "Replace a loop deleting its own map keys with clear in Go 1.21+ modules. Require fresh range bindings, a stable attributed map, unshadowed builtins, and a key type proven to compare equal to itself. Preserve ambiguous cases, internal comments, and generated, vendored or testdata sources; report decisions in a data table."
}
func (r *FindMapRangeClear) Tags() []string { return []string{"cleanup"} }
func (r *FindMapRangeClear) DataTables() []recipe.DataTableDescriptor {
	return []recipe.DataTableDescriptor{MapRangeClearTable.Descriptor()}
}
func (r *FindMapRangeClear) InitialValue(*recipe.ExecutionContext) any {
	return &mapClearState{modules: map[string]string{}, packages: map[string]bool{}, deletePackages: map[string]bool{}}
}
func (r *FindMapRangeClear) Scanner(acc any) recipe.TreeVisitor {
	return visitor.Init(&mapClearScanner{state: acc.(*mapClearState)})
}
func (r *FindMapRangeClear) Editor() recipe.TreeVisitor { return r.EditorWithData(r.InitialValue(nil)) }
func (r *FindMapRangeClear) EditorWithData(acc any) recipe.TreeVisitor {
	return visitor.Init(&mapClearVisitor{state: acc.(*mapClearState)})
}

type MapRangeClearRow struct {
	SourcePath, Loop, ModuleGoVersion, KeyType string
	Eligible                                   bool
	Reason                                     string
}

var MapRangeClearTable = recipe.NewDataTable[MapRangeClearRow]("org.openrewrite.golang.codequality.MapRangeClearDecisions", "Map range-delete decisions", "Loops containing a sole unqualified delete call, and the equivalence checks required to replace them with clear. A hold is not a defect finding.", []recipe.ColumnDescriptor{
	{Name: "sourcePath", DisplayName: "Source path", Description: "Source containing the loop.", Type: "String"},
	{Name: "loop", DisplayName: "Loop", Description: "Written candidate loop.", Type: "String"},
	{Name: "moduleGoVersion", DisplayName: "Module Go version", Description: "Nearest enclosing go.mod language version, if known.", Type: "String"},
	{Name: "keyType", DisplayName: "Key type", Description: "Attributed map key type, if available.", Type: "String"},
	{Name: "eligible", DisplayName: "Eligible", Description: "Whether the loop can be safely replaced with clear.", Type: "Boolean"},
	{Name: "reason", DisplayName: "Reason", Description: "Why the loop is held; empty when eligible.", Type: "String"},
})

type mapClearState struct {
	modules        map[string]string
	packages       map[string]bool
	deletePackages map[string]bool
}
type mapClearScanner struct {
	visitor.GoVisitor
	state *mapClearState
}

func mapClearPackage(cu *golang.CompilationUnit) string {
	n := ""
	if cu.PackageDecl != nil {
		n = cu.PackageDecl.Element.Name
	}
	return path.Dir(strings.ReplaceAll(cu.SourcePath, "\\", "/")) + ":" + n
}
func (v *mapClearScanner) VisitGoMod(gm *golang.GoMod, p any) java.Tree {
	version := ""
	for _, rp := range gm.Statements {
		if d, ok := rp.Element.(*golang.GoModDirective); ok && d.Keyword == "go" && len(d.Values) == 1 {
			version = d.Values[0].Text
		}
	}
	v.state.modules[path.Dir(strings.ReplaceAll(gm.SourcePath, "\\", "/"))] = version
	return gm
}
func (v *mapClearScanner) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	for _, rp := range cu.Statements {
		if mapClearDeclaration(rp.Element, "clear") {
			v.state.packages[mapClearPackage(cu)] = true
		}
		if mapClearDeclaration(rp.Element, "delete") {
			v.state.deletePackages[mapClearPackage(cu)] = true
		}
	}
	return cu
}
func mapClearDeclaration(s java.Statement, name string) bool {
	switch n := s.(type) {
	case *java.MethodDeclaration:
		return n.Name != nil && n.Name.Name == name
	case *java.VariableDeclarations:
		for _, rp := range n.Variables {
			if rp.Element.Name.Name == name {
				return true
			}
		}
	case *golang.TypeDecl:
		if n.Name != nil && n.Name.Name == name {
			return true
		}
		if n.Specs != nil {
			for _, rp := range n.Specs.Elements {
				if mapClearDeclaration(rp.Element, name) {
					return true
				}
			}
		}
	case *golang.DeclarationBlock:
		if n.Specs != nil {
			for _, rp := range n.Specs.Elements {
				if mapClearDeclaration(rp.Element, name) {
					return true
				}
			}
		}
	}
	return false
}

var mapClearVersion = regexp.MustCompile(`^1\.([0-9]+)(?:\.[0-9]+)?$`)

func (s *mapClearState) version(file string) (string, string) {
	file = strings.ReplaceAll(file, "\\", "/")
	best := ""
	for dir := range s.modules {
		if (dir == "." || strings.HasPrefix(file, dir+"/")) && (best == "" || (dir != "." && (best == "." || len(dir) > len(best)))) {
			best = dir
		}
	}
	ver := s.modules[best]
	m := mapClearVersion.FindStringSubmatch(ver)
	if m == nil {
		return ver, "module Go version unavailable"
	}
	minor, e := strconv.Atoi(m[1])
	if e != nil {
		return ver, "module Go version unavailable"
	}
	if minor < 21 {
		return ver, "module targets Go before 1.21"
	}
	return ver, ""
}

type mapClearNames struct {
	visitor.GoVisitor
	shadowed bool
}

func (v *mapClearNames) VisitIdentifier(id *java.Identifier, p any) java.J {
	if id.Name == "clear" {
		if m, ok := id.Type.(*java.JavaTypeMethod); !ok || id.FieldType != nil || matcher.GetFullyQualifiedName(m.DeclaringType) != "builtin" {
			v.shadowed = true
		}
	}
	return id
}

type mapClearComments struct {
	visitor.GoVisitor
	found bool
}

func (v *mapClearComments) VisitSpace(s java.Space, p any) java.Space {
	v.found = v.found || len(s.Comments()) > 0
	return s
}

type mapClearVisitor struct {
	deleteShadowed bool
	visitor.GoVisitor
	state               *mapClearState
	file, version, hold string
	shadowed            bool
}

func (v *mapClearVisitor) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	v.file = cu.SourcePath
	v.deleteShadowed = v.state.deletePackages[mapClearPackage(cu)]
	v.version, v.hold = v.state.version(cu.SourcePath)
	file := "/" + strings.ReplaceAll(cu.SourcePath, "\\", "/")
	if strings.Contains(file, "/vendor/") || strings.Contains(file, "/testdata/") {
		v.hold = "vendored or testdata source"
	}
	for _, c := range cu.Prefix.Comments() {
		if !c.Multiline {
			for _, line := range strings.Split(strings.ReplaceAll(c.Text, "\r", ""), "\n") {
				if strings.HasPrefix(line, " Code generated ") && strings.HasSuffix(line, " DO NOT EDIT.") {
					v.hold = "generated source"
				}
			}
		}
	}
	names := &mapClearNames{}
	visitor.Init(names).Visit(cu, nil)
	v.shadowed = names.shadowed || v.state.packages[mapClearPackage(cu)]
	return v.GoVisitor.VisitCompilationUnit(cu, p)
}

var mapClearArg = template.Expr("mapClearArg").WithType("map[string]any")
var mapClearTemplate = template.ExpressionTemplate(fmt.Sprintf("clear(%s)", mapClearArg)).Captures(mapClearArg).Build()

func (v *mapClearVisitor) VisitForEachLoop(loop *java.ForEachLoop, p any) java.J {
	loop = v.GoVisitor.VisitForEachLoop(loop, p).(*java.ForEachLoop)
	body, ok := loop.Body.Element.(*java.Block)
	if !ok {
		return loop
	}
	var call *java.MethodInvocation
	for _, rp := range body.Statements {
		if _, empty := rp.Element.(*java.Empty); empty {
			continue
		}
		if call != nil {
			return loop
		}
		call, ok = rp.Element.(*java.MethodInvocation)
		if !ok {
			return loop
		}
	}
	if call == nil || call.Name == nil || call.Name.Name != "delete" || call.Select != nil {
		return loop
	}
	reason, key := v.inspect(loop, call)
	var replacement *java.MethodInvocation
	if reason == "" {
		replacement, _ = mapClearTemplate.Instantiate(template.NewMatchResult().Bind(mapClearArg, loop.Control.Iterable.Element)).(*java.MethodInvocation)
		if replacement == nil || replacement.MethodType == nil || matcher.GetFullyQualifiedName(replacement.MethodType.DeclaringType) != "builtin" {
			reason = "replacement attribution unavailable"
		}
	}
	if ctx, ok := p.(*recipe.ExecutionContext); ok {
		MapRangeClearTable.InsertRow(ctx, MapRangeClearRow{v.file, strings.TrimSpace(printer.Print(loop)), v.version, key, reason == "", reason})
	}
	if reason != "" {
		return loop
	}
	// clear is a polymorphic builtin. Its compiler-attributed scaffold uses
	// map[string]any; specialize the sole parameter to the already-proven map
	// type without mutating either the template or the original delete call.
	method := *replacement.MethodType
	method.ParameterTypes = []java.JavaType{mapClearType(loop.Control.Iterable.Element)}
	name := *replacement.Name
	name.Type = &method
	replacement.MethodType, replacement.Name = &method, &name
	return replacement.WithPrefix(loop.Prefix)
}
func (v *mapClearVisitor) inspect(loop *java.ForEachLoop, call *java.MethodInvocation) (string, string) {
	key := ""
	var kt java.JavaType
	if mt, ok := mapClearType(loop.Control.Iterable.Element).(*java.JavaTypeParameterized); ok && matcher.GetFullyQualifiedName(mt.Type) == "map" && len(mt.TypeParameters) == 2 {
		kt = mt.TypeParameters[0]
		key = matcher.GetFullyQualifiedName(kt)
	}
	hold := func(s string) (string, string) { return s, key }
	if v.hold != "" {
		return hold(v.hold)
	}
	if v.deleteShadowed {
		return hold("delete may be shadowed by a package declaration")
	}
	if call.MethodType == nil || matcher.GetFullyQualifiedName(call.MethodType.DeclaringType) != "builtin" || len(call.Arguments.Elements) != 2 {
		return hold("delete is not an attributed builtin with two arguments")
	}
	if v.shadowed {
		return hold("clear may be shadowed in this file or package")
	}
	a, ok := loop.Control.Variable.Element.(*golang.MultiAssignment)
	if !ok || java.FindMarker[golang.ShortVarDecl](a.Markers) == nil || len(a.Variables) < 1 || len(a.Variables) > 2 {
		return hold("range variables are not fresh local declarations")
	}
	if len(a.Variables) == 2 {
		if id, ok := a.Variables[1].Element.(*java.Identifier); !ok || id.Name != "_" {
			return hold("range value binding is not blank")
		}
	}
	k, ok := a.Variables[0].Element.(*java.Identifier)
	if !ok || k.Name == "_" || k.FieldType == nil {
		return hold("range key binding attribution unavailable")
	}
	arg, ok := call.Arguments.Elements[1].Element.(*java.Identifier)
	if !ok || arg.FieldType == nil || arg.FieldType != k.FieldType {
		return hold("delete key is not the range key binding")
	}
	if !mapClearSameStable(loop.Control.Iterable.Element, call.Arguments.Elements[0].Element) {
		return hold("delete map is not the same stable attributed map expression")
	}
	if kt == nil {
		return hold("map key type attribution unavailable")
	}
	// Floating/complex/interface keys can contain NaN, whose deletion by key
	// leaves entries behind. Named/composite/generic keys need further proof.
	switch key {
	case "bool", "string", "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64", "uintptr", "byte", "rune":
	default:
		return hold("key type is not proven reflexive")
	}
	comments := &mapClearComments{}
	visitor.Init(comments).Visit(loop.WithPrefix(java.EmptySpace), nil)
	if comments.found {
		return hold("loop contains comments requiring preservation")
	}
	return "", key
}
func mapClearSameStable(a, b java.Expression) bool {
	switch x := a.(type) {
	case *java.Identifier:
		y, ok := b.(*java.Identifier)
		return ok && x.FieldType != nil && x.FieldType == y.FieldType
	case *java.FieldAccess:
		y, ok := b.(*java.FieldAccess)
		return ok && x.Name.Element.FieldType != nil && x.Name.Element.FieldType == y.Name.Element.FieldType && mapClearSameStable(x.Target, y.Target)
	}
	return false
}

func mapClearType(e java.Expression) java.JavaType {
	switch n := e.(type) {
	case *java.Identifier:
		return n.Type
	case *java.FieldAccess:
		return n.Type
	}
	return nil
}
