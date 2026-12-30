/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package errorhandling

import (
	"go/version"
	"path"
	"strings"

	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// This scan belongs only to the errors.Is comparison family. It deliberately
// holds collisions rather than attempting general lexical scope reconstruction.
type errorsIsRecipe struct{ recipe.ScanningBase }

func (errorsIsRecipe) InitialValue(*recipe.ExecutionContext) any {
	return &errorsIsAcc{modules: map[string]string{}, moduleNames: map[string]string{}, blocked: map[string]string{}}
}
func (errorsIsRecipe) Scanner(acc any) recipe.TreeVisitor {
	return visitor.Init(&errorsIsScanner{acc: acc.(*errorsIsAcc)})
}
func (errorsIsRecipe) DataTables() []recipe.DataTableDescriptor {
	return []recipe.DataTableDescriptor{ErrorsIsHeldComparisons.Descriptor()}
}

type ErrorsIsHeldComparison struct{ SourcePath, Comparison, Reason string }

var ErrorsIsHeldComparisons = recipe.NewDataTable[ErrorsIsHeldComparison](
	"org.openrewrite.golang.table.ErrorsIsHeldComparisons", "Held errors.Is comparisons",
	"Comparisons left unchanged because safe wrapper-aware conversion was not proven. Review these cases; this table does not authorize delivery.",
	[]recipe.ColumnDescriptor{
		{Name: "sourcePath", DisplayName: "Source path", Description: "File containing the held comparison.", Type: "String"},
		{Name: "comparison", DisplayName: "Comparison", Description: "The original comparison held for review.", Type: "String"},
		{Name: "reason", DisplayName: "Reason", Description: "Why this comparison was held.", Type: "String"},
	})

type errorsIsAcc struct {
	modules     map[string]string
	moduleNames map[string]string
	blocked     map[string]string
	invalidPath bool
}

// Accept portable relative paths only. Absolute, drive, URI and escaping paths
// cannot establish ownership. Backslashes and harmless dot segments normalize.
func errorsIsPath(raw string) (string, bool) {
	s := strings.ReplaceAll(raw, "\\", "/")
	if s == "" || strings.HasPrefix(s, "/") || strings.Contains(s, ":") {
		return "", false
	}
	s = path.Clean(s)
	return s, s != ".." && !strings.HasPrefix(s, "../")
}
func (a *errorsIsAcc) moduleReason(file string) string {
	if a == nil {
		return "owning module was not scanned"
	}
	if a.invalidPath {
		return "untrusted source path in supplied evidence"
	}
	f, ok := errorsIsPath(file)
	if !ok {
		return "untrusted source path"
	}
	for d := path.Dir(f); ; d = path.Dir(d) {
		if v, exists := a.modules[d]; exists {
			if v == "" {
				return "owning go.mod is unparsed, invalid or conflicting"
			}
			if version.Compare("go"+v, "go1.13") < 0 {
				return "owning module requires Go " + v + "; errors.Is requires Go 1.13"
			}
			return ""
		}
		if d == "." {
			break
		}
	}
	return "no known owning go.mod"
}

type errorsIsScanner struct {
	visitor.GoVisitor
	acc *errorsIsAcc
	dir string
}

func (s *errorsIsScanner) PreVisit(t java.Tree, p any) java.Tree {
	var source string
	switch n := t.(type) {
	case *java.ParseError:
		source = n.SourcePath
	case interface{ GetSourcePath() string }:
		switch t.(type) {
		case *golang.CompilationUnit, *golang.GoMod:
			return t
		}
		source = n.GetSourcePath()
	default:
		return t
	}
	f, ok := errorsIsPath(source)
	if !ok {
		s.acc.invalidPath = true
		return t
	}
	if path.Base(f) == "go.mod" {
		s.acc.modules[path.Dir(f)] = ""
	}
	if strings.HasSuffix(f, ".go") {
		s.acc.blocked[path.Dir(f)] = "incomplete supplied package file"
	}
	return t
}
func (s *errorsIsScanner) VisitGoMod(gm *golang.GoMod, p any) java.Tree {
	f, ok := errorsIsPath(gm.SourcePath)
	if !ok {
		s.acc.invalidPath = true
		return gm
	}
	if path.Base(f) != "go.mod" {
		return gm
	}
	ver := "1.16"
	moduleName := ""
	mods, gos := 0, 0
	valid := !errorsIsParseFailure(gm.Markers)
	for _, rp := range gm.Statements {
		d, ok := rp.Element.(*golang.GoModDirective)
		if !ok {
			if b, ok := rp.Element.(*golang.GoModBlock); ok && (b.Keyword == "go" || b.Keyword == "module") {
				valid = false
			}
			continue
		}
		switch d.Keyword {
		case "module":
			mods++
			valid = valid && len(d.Values) == 1 && d.Values[0].Text != ""
			if len(d.Values) == 1 {
				moduleName = d.Values[0].Text
			}
		case "go":
			gos++
			if len(d.Values) != 1 {
				valid = false
			} else {
				ver = d.Values[0].Text
				valid = valid && version.IsValid("go"+ver)
			}
		}
	}
	if !valid || mods != 1 || gos > 1 {
		ver = ""
	}
	dir := path.Dir(f)
	if prior, exists := s.acc.modules[dir]; exists && prior != ver {
		ver = ""
	}
	if prior, exists := s.acc.moduleNames[dir]; exists && prior != moduleName {
		ver = ""
	}
	s.acc.moduleNames[dir] = moduleName
	s.acc.modules[dir] = ver
	return gm
}
func (s *errorsIsScanner) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	f, ok := errorsIsPath(cu.SourcePath)
	if !ok {
		s.acc.invalidPath = true
		return cu
	}
	s.dir = path.Dir(f)
	if cu.PackageDecl == nil || cu.PackageDecl.Element == nil || errorsIsParseFailure(cu.Markers) {
		s.acc.blocked[s.dir] = "incomplete supplied package file"
	}
	return s.GoVisitor.VisitCompilationUnit(cu, p)
}
func (s *errorsIsScanner) VisitImport(i *java.Import, p any) java.J {
	// Imports are file scoped, but a conservative directory-wide hold also
	// accounts for supplied build variants and external test packages.
	name := path.Base(i.Path())
	if i.Alias != nil && i.Alias.Element != nil {
		name = i.Alias.Element.Name
	}
	if (i.Path() == "errors" && name != "errors") || (name == "errors" && i.Path() != "errors") || name == "." {
		s.acc.blocked[s.dir] = "errors import binding is ambiguous or aliased"
	}
	return i
}
func (s *errorsIsScanner) VisitIdentifier(id *java.Identifier, p any) java.J {
	if id.Name == "errors" && (id.FieldType != nil || !exactErrorsIsType(id.Type, "errors")) {
		s.acc.blocked[s.dir] = "errors name is declared or shadowed in supplied package files"
	}
	return id
}
func exactErrorsIsType(t java.JavaType, name string) bool {
	c := matcher.AsClass(t)
	return c != nil && c.FullyQualifiedName == name
}

type errorsIsVisitor struct {
	visitor.GoVisitor
	acc *errorsIsAcc
	cu  *golang.CompilationUnit
}

func (v *errorsIsVisitor) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	v.cu = cu
	return v.GoVisitor.VisitCompilationUnit(cu, p)
}
func (v *errorsIsVisitor) hold(bin *java.Binary, reason string, p any) java.J {
	if ctx, ok := p.(*recipe.ExecutionContext); ok && v.cu != nil {
		ErrorsIsHeldComparisons.InsertRow(ctx, ErrorsIsHeldComparison{v.cu.SourcePath, printer.Print(bin), reason})
	}
	return bin
}
func (v *errorsIsVisitor) reason() string {
	if v.cu == nil {
		return "source file is unavailable"
	}
	if reason := v.acc.moduleReason(v.cu.SourcePath); reason != "" {
		return reason
	}
	f, _ := errorsIsPath(v.cu.SourcePath)
	return v.acc.blocked[path.Dir(f)]
}

func errorsIsParseFailure(markers java.Markers) bool {
	for _, m := range markers.Entries() {
		switch x := m.(type) {
		case java.ParseExceptionResult, *java.ParseExceptionResult:
			return true
		case java.GenericMarker:
			if strings.HasSuffix(x.JavaType, ".ParseExceptionResult") {
				return true
			}
		case *java.GenericMarker:
			if x != nil && strings.HasSuffix(x.JavaType, ".ParseExceptionResult") {
				return true
			}
		}
	}
	return false
}
