/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package simplification

import (
	"path"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	recipegolang "github.com/openrewrite/rewrite/rewrite-go/pkg/recipe/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/template"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

type discardHazard struct{ source, expression, reason string }
type discardAcc struct {
	versions *goModuleVersions
	hazards  []discardHazard
	packages map[string]map[string]bool
}

func newDiscardAcc() *discardAcc {
	return &discardAcc{versions: newGoModuleVersions(), packages: map[string]map[string]bool{}}
}

type discardScanner struct {
	visitor.GoVisitor
	acc *discardAcc
}

func (v *discardScanner) VisitGoMod(gm *golang.GoMod, p any) java.Tree {
	return visitor.Init(&goModuleScanner{acc: v.acc.versions}).Visit(gm, p)
}
func (v *discardScanner) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	key := readDirPackage(cu)
	names := v.acc.packages[key]
	if names == nil {
		names = map[string]bool{}
		v.acc.packages[key] = names
	}
	for _, statement := range cu.Statements {
		readDirPackageNames(statement.Element, names)
	}
	// Test and vendor sources participate: their writes can affect the same
	// standard-library variables even though vendor references are not edited.
	for _, ref := range discardReferences(cu) {
		reason := ""
		if !ref.resolved {
			reason = "Discard binding is unresolved"
		} else if ref.kind == "write" {
			reason = "Discard variable is assigned"
		} else if ref.kind == "address" {
			reason = "Discard variable address is observed"
		}
		if reason != "" {
			v.acc.hazards = append(v.acc.hazards, discardHazard{cu.SourcePath, strings.TrimSpace(printer.Print(ref.expr)), reason})
		}
	}
	return cu
}
func (a *discardAcc) hazard() discardHazard {
	if len(a.hazards) == 0 {
		return discardHazard{}
	}
	// Scanning order is not a stable way to choose the reported prerequisite.
	best := a.hazards[0]
	for _, h := range a.hazards[1:] {
		if h.source < best.source || h.source == best.source && (h.expression < best.expression || h.expression == best.expression && h.reason < best.reason) {
			best = h
		}
	}
	return best
}
func (a *discardAcc) decision(cu *golang.CompilationUnit, ref discardRef, importReason string) (string, string, discardHazard) {
	version, reason := a.versions.version(cu.SourcePath)
	if reason != "" {
		return version, reason, discardHazard{}
	}
	for _, part := range strings.Split(strings.ReplaceAll(cu.SourcePath, "\\", "/"), "/") {
		if part == "vendor" {
			return version, "vendored source", discardHazard{}
		}
	}
	hazard := a.hazard()
	if hazard.reason != "" {
		return version, hazard.reason, hazard
	}
	if !ref.resolved {
		return version, "Discard binding is unresolved", discardHazard{}
	}
	if ref.pkg != "io/ioutil" {
		return version, "already io.Discard", discardHazard{}
	}
	if _, bare := ref.expr.(*java.Identifier); bare {
		return version, "dot ioutil import requires import-usage review", discardHazard{}
	}
	if importReason != "" {
		return version, importReason, discardHazard{}
	}
	return version, "", discardHazard{}
}

type discardRef struct {
	expr      java.Expression
	pkg, kind string
	resolved  bool
}
type discardInventory struct {
	visitor.GoVisitor
	imports    map[string]string
	dotImports []string
	refs       []discardRef
	uses       map[uuid.UUID]string
}

func discardReferences(cu *golang.CompilationUnit) []discardRef {
	v := &discardInventory{imports: map[string]string{}, uses: map[uuid.UUID]string{}}
	if cu.Imports != nil {
		for _, rp := range cu.Imports.Elements {
			imp := rp.Element
			pkg := imp.Path()
			if pkg != "io" && pkg != "io/ioutil" {
				continue
			}
			name := path.Base(pkg)
			if imp.Alias != nil {
				name = imp.Alias.Element.Name
			}
			if name == "." {
				v.dotImports = append(v.dotImports, pkg)
			} else if name != "_" {
				v.imports[name] = pkg
			}
		}
	}
	visitor.Init(v).Visit(cu, nil)
	for i := range v.refs {
		if use := v.uses[v.refs[i].expr.GetID()]; use != "" {
			v.refs[i].kind = use
		}
	}
	return v.refs
}
func discardOperand(e java.Expression) java.Expression {
	for {
		p, ok := e.(*java.Parentheses)
		if !ok {
			return e
		}
		e = p.Tree.Element
	}
}
func (v *discardInventory) mark(e java.Expression, kind string) {
	if e = discardOperand(e); e != nil {
		v.uses[e.GetID()] = kind
	}
}
func (v *discardInventory) VisitAssignment(a *java.Assignment, p any) java.J {
	v.mark(a.Variable, "write")
	return v.GoVisitor.VisitAssignment(a, p)
}
func (v *discardInventory) VisitMultiAssignment(a *golang.MultiAssignment, p any) java.J {
	for _, x := range a.Variables {
		v.mark(x.Element, "write")
	}
	return v.GoVisitor.VisitMultiAssignment(a, p)
}
func (v *discardInventory) VisitGoUnary(u *golang.Unary, p any) java.J {
	if u.Operator.Element == golang.AddressOf {
		v.mark(u.Expression, "address")
	}
	return v.GoVisitor.VisitGoUnary(u, p)
}
func discardOwner(id *java.Identifier) string {
	if id == nil || id.FieldType == nil || id.FieldType.Name != "Discard" {
		return ""
	}
	owner := matcher.GetFullyQualifiedName(id.FieldType.Owner)
	if owner == "io" || owner == "io/ioutil" {
		return owner
	}
	return ""
}
func (v *discardInventory) VisitFieldAccess(f *java.FieldAccess, p any) java.J {
	if f.Name.Element != nil && f.Name.Element.Name == "Discard" {
		pkg := discardOwner(f.Name.Element)
		if pkg != "" {
			v.refs = append(v.refs, discardRef{f, pkg, "read", true})
		} else if target, ok := f.Target.(*java.Identifier); ok && target.FieldType == nil {
			// Import spelling is evidence of an unresolved candidate only;
			// it never authorizes a replacement or claims a resolved symbol.
			known := matcher.GetFullyQualifiedName(target.Type)
			if known == "io" || known == "io/ioutil" {
				pkg = known
			} else if known == "" {
				pkg = v.imports[target.Name]
			}
			if pkg != "" {
				v.refs = append(v.refs, discardRef{f, pkg, "unresolved", false})
			}
		}
	}
	return v.GoVisitor.VisitFieldAccess(f, p)
}
func (v *discardInventory) VisitIdentifier(id *java.Identifier, p any) java.J {
	if id.Name == "Discard" {
		if parent, ok := v.Cursor().Parent().Value().(*java.FieldAccess); !ok || parent.Name.Element != id {
			if pkg := discardOwner(id); pkg != "" {
				v.refs = append(v.refs, discardRef{id, pkg, "read", true})
			} else if id.FieldType == nil && len(v.dotImports) > 0 {
				v.refs = append(v.refs, discardRef{id, strings.Join(v.dotImports, " or "), "unresolved", false})
			}
		}
	}
	return v.GoVisitor.VisitIdentifier(id, p)
}

// Reuse an existing unshadowed io qualifier, or pick a fresh one. Dot imports
// require an import-usage proof the current cleanup service does not provide.
func discardQualifier(cu *golang.CompilationUnit, acc *discardAcc) (string, bool, string) {
	names := map[string]bool{}
	bindings := map[string]bool{}
	for name := range acc.packages[readDirPackage(cu)] {
		names[name] = true
	}
	importNames := map[*java.Identifier]bool{}
	if cu.Imports != nil {
		for _, rp := range cu.Imports.Elements {
			if rp.Element.Alias != nil {
				importNames[rp.Element.Alias.Element] = true
			}
		}
	}
	visitor.Walk(cu, func(t java.Tree) bool {
		if id, ok := t.(*java.Identifier); ok {
			names[id.Name] = true
			if !importNames[id] && (id.FieldType != nil || !matcher.IsOfClassType(id.Type, "io")) {
				bindings[id.Name] = true
			}
		}
		return true
	})
	if cu.Imports != nil {
		for _, rp := range cu.Imports.Elements {
			imp := rp.Element
			pkg := imp.Path()
			q := path.Base(pkg)
			if imp.Alias != nil {
				q = imp.Alias.Element.Name
			}
			names[q] = true
			if pkg == "io/ioutil" && q == "." {
				return "", false, "dot ioutil import requires import-usage review"
			}
			if pkg != "io" {
				continue
			}
			if q == "." || q == "_" {
				return "", false, "dot or blank io import requires import-usage review"
			}
			if bindings[q] {
				return "", false, "existing io qualifier may be shadowed"
			}
			return q, false, ""
		}
	}
	q := "io"
	for i := 1; names[q]; i++ {
		q = "rewriteio"
		if i > 1 {
			q += strconv.Itoa(i)
		}
	}
	return q, true, ""
}

var discardValue = template.ExpressionTemplate("io.Discard").Imports("io").Build()

type discardEditor struct {
	visitor.GoVisitor
	acc          *discardAcc
	replacements map[uuid.UUID]bool
	qualifier    string
}

func (v *discardEditor) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	v.replacements = map[uuid.UUID]bool{}
	refs := discardReferences(cu)
	if len(refs) == 0 {
		return cu
	}
	q, add, importReason := discardQualifier(cu, v.acc)
	for _, ref := range refs {
		if _, reason, _ := v.acc.decision(cu, ref, importReason); reason == "" {
			v.replacements[ref.expr.GetID()] = true
		}
	}
	if len(v.replacements) == 0 {
		return cu
	}
	v.qualifier = q
	if add {
		var alias *string
		if q != "io" {
			alias = &q
		}
		recipegolang.MaybeAddImport(v, "io", alias, false)
	}
	v.DoAfterVisit(recipe.Service[*recipegolang.ImportService](nil).RemoveUnusedImportsVisitor())
	return v.GoVisitor.VisitCompilationUnit(cu, p)
}
func (v *discardEditor) VisitFieldAccess(f *java.FieldAccess, p any) java.J {
	f = v.GoVisitor.VisitFieldAccess(f, p).(*java.FieldAccess)
	if !v.replacements[f.GetID()] {
		return f
	}
	replacement := discardValue.Apply(v.Cursor(), nil)
	if replacement == nil {
		return f
	}
	next := replacement.(*java.FieldAccess)
	if v.qualifier != "io" {
		q := *next.Target.(*java.Identifier)
		q.Name = v.qualifier
		next.Target = &q
	}
	return next
}
