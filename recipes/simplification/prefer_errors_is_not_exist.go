/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package simplification

import (
	"go/version"
	"path"
	"strings"

	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	recipego "github.com/openrewrite/rewrite/rewrite-go/pkg/recipe/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/template"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// PreferErrorsIsForOsCheck intentionally broadens existence checks to wrapped
// errors and custom Is methods. The os functions are not deprecated.
type PreferErrorsIsForOsCheck struct{ recipe.ScanningBase }

func (*PreferErrorsIsForOsCheck) Name() string {
	return "org.openrewrite.golang.codequality.PreferErrorsIsForOsCheck"
}
func (*PreferErrorsIsForOsCheck) DisplayName() string {
	return "Prefer errors.Is for os existence checks"
}
func (*PreferErrorsIsForOsCheck) Description() string {
	return "Modernize resolved standard-library `os.IsNotExist` and `os.IsExist` calls to `errors.Is` with `os.ErrNotExist` and `os.ErrExist` in modules targeting Go 1.13 or newer. This intentionally recognizes wrapped errors and may invoke custom `Is` methods, changing results and side effects. Keep go.mod unchanged and report calls held for unknown, old or conflicting module evidence or unsafe import bindings."
}
func (*PreferErrorsIsForOsCheck) Tags() []string { return []string{"modernization", "error-handling"} }

// OsExistenceCheckRow records a candidate's eligibility, including held calls.
type OsExistenceCheckRow struct{ SourcePath, Function, ModulePath, GoVersion, Decision, Reason string }

var OsExistenceChecks = recipe.NewDataTable[OsExistenceCheckRow](
	"org.openrewrite.golang.codequality.PreferErrorsIsForOsCheck$Impact", "OS existence check modernization", "Resolved or uncertain os existence calls and the evidence for rewriting or holding them.",
	[]recipe.ColumnDescriptor{
		{Name: "sourcePath", DisplayName: "Source path", Description: "File containing the call.", Type: "String"},
		{Name: "function", DisplayName: "Function", Description: "Candidate function name.", Type: "String"},
		{Name: "modulePath", DisplayName: "Module file", Description: "Nearest owning go.mod path, when known.", Type: "String"},
		{Name: "goVersion", DisplayName: "Go version", Description: "Declared version, or implicit 1.16 for a present go.mod without a go directive.", Type: "String"},
		{Name: "decision", DisplayName: "Decision", Description: "rewritten or held.", Type: "String"},
		{Name: "reason", DisplayName: "Reason", Description: "Eligibility or why the call requires review.", Type: "String"},
	})

func (*PreferErrorsIsForOsCheck) DataTables() []recipe.DataTableDescriptor {
	return []recipe.DataTableDescriptor{OsExistenceChecks.Descriptor()}
}
func (*PreferErrorsIsForOsCheck) InitialValue(*recipe.ExecutionContext) any {
	return &osCheckAcc{modules: map[string]osCheckModule{}, names: map[string]map[string]bool{}, uncertain: map[string]bool{}, unparsedDirs: map[string]bool{}}
}
func (*PreferErrorsIsForOsCheck) Scanner(a any) recipe.TreeVisitor {
	return visitor.Init(&osCheckScanner{acc: a.(*osCheckAcc)})
}
func (*PreferErrorsIsForOsCheck) EditorWithData(a any) recipe.TreeVisitor {
	return visitor.Init(&osCheckEditor{acc: a.(*osCheckAcc)})
}

type osCheckModule struct{ file, version, reason string }
type osCheckAcc struct {
	modules map[string]osCheckModule
	// Conservatively reserve non-package identifiers across every supplied file
	// and build variant in a package. This includes locals in other functions:
	// without a lexical scope API a false hold is preferable to capturing a name.
	names        map[string]map[string]bool
	uncertain    map[string]bool
	unparsedDirs map[string]bool
}

func osCheckPath(p string) string { return path.Clean(strings.ReplaceAll(p, "\\", "/")) }
func osCheckPackage(cu *golang.CompilationUnit) string {
	if cu.PackageDecl == nil || cu.PackageDecl.Element == nil {
		return ""
	}
	return path.Dir(osCheckPath(cu.SourcePath)) + "\x00" + cu.PackageDecl.Element.Name
}
func (a *osCheckAcc) owner(source string) osCheckModule {
	normalized := osCheckPath(source)
	if normalized == ".." || strings.HasPrefix(normalized, "../") {
		return osCheckModule{reason: "source path escapes supplied module roots"}
	}
	dir := path.Dir(normalized)
	for {
		if m, ok := a.modules[dir]; ok {
			return m
		}
		next := path.Dir(dir)
		if next == dir || (len(dir) == 2 && dir[1] == ':') {
			break
		}
		dir = next
	}
	return osCheckModule{reason: "unknown owning go.mod"}
}

type osCheckScanner struct {
	visitor.GoVisitor
	acc   *osCheckAcc
	names map[string]bool
}

// A supplied but unparsed go.mod still establishes a boundary: never let
// an outer module's version leak through it.
func (s *osCheckScanner) PreVisit(t java.Tree, p any) java.Tree {
	source := ""
	if sf, ok := t.(interface{ GetSourcePath() string }); ok {
		source = sf.GetSourcePath()
	}
	if failed, ok := t.(*java.ParseError); ok {
		source = failed.SourcePath
		if strings.HasSuffix(source, ".go") {
			s.acc.unparsedDirs[path.Dir(osCheckPath(source))] = true
		}
	}
	if source != "" {
		file := osCheckPath(source)
		if path.Base(file) == "go.mod" {
			if _, parsed := t.(*golang.GoMod); !parsed {
				s.acc.modules[path.Dir(file)] = osCheckModule{file: file, reason: "unparsed owning go.mod"}
			}
		}
	}
	return t
}
func (s *osCheckScanner) VisitGoMod(gm *golang.GoMod, p any) java.Tree {
	file := osCheckPath(gm.SourcePath)
	if path.Base(file) != "go.mod" {
		return gm
	}
	m := osCheckModule{file: file, version: "1.16"}
	count, modules := 0, 0
	for _, rp := range gm.Statements {
		if d, ok := rp.Element.(*golang.GoModDirective); ok {
			if d.Keyword == "module" {
				modules++
				if len(d.Values) != 1 {
					m.reason = "invalid module directive"
				}
			}
			if d.Keyword == "go" {
				count++
				if len(d.Values) == 1 {
					m.version = d.Values[0].Text
				} else {
					m.reason = "invalid go directive"
				}
			}
		} else if b, ok := rp.Element.(*golang.GoModBlock); ok && (b.Keyword == "go" || b.Keyword == "module") {
			m.reason = "invalid module/version block"
		}
	}
	if modules != 1 || count > 1 || !version.IsValid("go"+m.version) {
		m.reason = "invalid or conflicting module/version directives"
	}
	if marker := java.FindMarker[golang.GoResolutionResult](gm.Markers); marker != nil {
		mv := marker.GoVersion
		if mv == "" {
			mv = "1.16"
		}
		if mv != m.version || (marker.Path != "" && osCheckPath(marker.Path) != file) {
			m.reason = "conflicting go.mod resolution evidence"
		}
	}
	dir := path.Dir(file)
	if prior, ok := s.acc.modules[dir]; ok && prior != m {
		m.reason = "conflicting go.mod files"
	}
	s.acc.modules[dir] = m
	return gm
}
func (s *osCheckScanner) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	key := osCheckPackage(cu)
	if s.acc.names[key] == nil {
		s.acc.names[key] = map[string]bool{}
	}
	s.names = s.acc.names[key]
	if java.HasMarker[golang.PartialTypeAttribution](cu.Markers) {
		s.acc.uncertain[key] = true
	}
	return s.GoVisitor.VisitCompilationUnit(cu, p)
}
func (s *osCheckScanner) VisitImport(i *java.Import, p any) java.J {
	// Import names are file-scoped, not package declarations. Their binding is
	// checked in the editor; don't mistake an alias declaration for a local.
	return i
}
func (s *osCheckScanner) VisitIdentifier(id *java.Identifier, p any) java.J {
	if s.names != nil && !(id.FieldType == nil && matcher.GetFullyQualifiedName(id.Type) == "errors") {
		s.names[id.Name] = true
	}
	return id
}

var osCheckNotExist = template.ExpressionTemplate("errors.Is(nil, os.ErrNotExist)").Imports("errors", "os").Build()
var osCheckExist = template.ExpressionTemplate("errors.Is(nil, os.ErrExist)").Imports("errors", "os").Build()

type osCheckEditor struct {
	visitor.GoVisitor
	acc                       *osCheckAcc
	cu                        *golang.CompilationUnit
	module                    osCheckModule
	names                     map[string]bool
	errorsName, bindingReason string
	addErrors                 bool
}

func (v *osCheckEditor) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	v.cu = cu
	v.module = v.acc.owner(cu.SourcePath)
	v.names = v.acc.names[osCheckPackage(cu)]
	v.errorsName = "errors"
	v.bindingReason = ""
	v.addErrors = true
	if v.acc.uncertain[osCheckPackage(cu)] || v.acc.unparsedDirs[path.Dir(osCheckPath(cu.SourcePath))] {
		v.bindingReason = "partial type attribution in supplied package files"
	}
	if marker := java.FindMarker[golang.GoResolutionResult](cu.Markers); marker != nil {
		mv := marker.GoVersion
		if mv == "" {
			mv = "1.16"
		}
		if mv != v.module.version || (marker.Path != "" && osCheckPath(marker.Path) != v.module.file) {
			v.module.reason = "conflicting source/module resolution evidence"
		}
	}
	if osCheckPackage(cu) == "" {
		v.bindingReason = "unknown package"
	}
	if cu.Imports != nil {
		count := 0
		for _, rp := range cu.Imports.Elements {
			imp := rp.Element
			name := osCheckImportName(imp)
			if imp.Path() == "errors" {
				count++
				v.addErrors = false
				v.errorsName = name
				if name == "." || name == "_" {
					v.bindingReason = "dot or blank errors import"
				}
			} else if name == "errors" {
				v.bindingReason = "errors import name belongs to another package"
			}
		}
		if count > 1 {
			v.bindingReason = "multiple errors imports"
		}
	}
	if v.names[v.errorsName] {
		v.bindingReason = "errors binding may be shadowed in supplied package files"
	}
	return v.GoVisitor.VisitCompilationUnit(cu, p)
}
func osCheckImportName(i *java.Import) string {
	if i.Alias != nil && i.Alias.Element != nil {
		return i.Alias.Element.Name
	}
	return path.Base(i.Path())
}
func (v *osCheckEditor) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	mi = v.GoVisitor.VisitMethodInvocation(mi, p).(*java.MethodInvocation)
	if mi.Name == nil || (mi.Name.Name != "IsNotExist" && mi.Name.Name != "IsExist") {
		return mi
	}
	owner := matcher.DeclaringTypeFQN(mi)
	// Definite non-os calls are not candidates. Unattributed calls are reported
	// only when the file imports os under the syntactic receiver binding.
	osName, count := "", 0
	if v.cu.Imports != nil {
		for _, rp := range v.cu.Imports.Elements {
			if rp.Element.Path() == "os" {
				osName = osCheckImportName(rp.Element)
				count++
			}
		}
	}
	candidate := false
	if mi.Select == nil {
		candidate = osName == "."
	} else if id, ok := mi.Select.Element.(*java.Identifier); ok {
		candidate = id.Name == osName
	}
	if owner != "os" && (owner != "" || !candidate) {
		return mi
	}
	reason := v.module.reason
	if reason == "" && version.Compare("go"+v.module.version, "go1.13") < 0 {
		reason = "owning module targets Go before 1.13"
	}
	if owner != "os" || mi.MethodType == nil || mi.MethodType.Name != mi.Name.Name {
		reason = "unresolved standard os function identity"
	}
	if !candidate || count != 1 || osName == "_" {
		reason = "unresolved os import binding"
	}
	if mi.Select != nil {
		id, ok := mi.Select.Element.(*java.Identifier)
		if !ok || id.FieldType != nil || matcher.GetFullyQualifiedName(id.Type) != "os" {
			reason = "unresolved os receiver binding"
		}
	}
	if reason == "" {
		reason = v.bindingReason
	}
	sentinel := "ErrNotExist"
	if mi.Name.Name == "IsExist" {
		sentinel = "ErrExist"
	}
	if osName == "." {
		if v.names[sentinel] {
			reason = "dot-imported os sentinel may be shadowed"
		}
		for _, rp := range v.cu.Imports.Elements {
			if rp.Element.Path() != "os" && osCheckImportName(rp.Element) == "." {
				reason = "multiple dot imports make sentinel binding uncertain"
			}
		}
	}
	if len(mi.Arguments.Elements) != 1 {
		reason = "unexpected os call arguments"
	}
	row := OsExistenceCheckRow{SourcePath: v.cu.SourcePath, Function: mi.Name.Name, ModulePath: v.module.file, GoVersion: v.module.version, Decision: "held", Reason: reason}
	if reason != "" {
		if ctx, ok := p.(*recipe.ExecutionContext); ok {
			OsExistenceChecks.InsertRow(ctx, row)
		}
		return mi
	}
	tmpl := osCheckNotExist
	if sentinel == "ErrExist" {
		tmpl = osCheckExist
	}
	built := tmpl.Instantiate(template.NewMatchResult()).(*java.MethodInvocation)
	target := built.Select.Element.(*java.Identifier).WithName(v.errorsName)
	selectPad := *built.Select
	if mi.Select != nil {
		selectPad = *mi.Select
		target = target.WithPrefix(mi.Select.Element.(*java.Identifier).Prefix)
	}
	selectPad.Element = target
	field := built.Arguments.Elements[1].Element.(*java.FieldAccess)
	var value java.Expression
	if osName == "." {
		value = field.Name.Element.WithPrefix(field.Prefix)
	} else {
		copyField := *field
		copyField.Target = field.Target.(*java.Identifier).WithName(osName)
		value = &copyField
	}
	args := mi.Arguments
	args.Elements = []java.RightPadded[java.Expression]{mi.Arguments.Elements[0], built.Arguments.Elements[1]}
	args.Elements[1].Element = value
	result := *mi
	result.Select = &selectPad
	result.Name = mi.Name.WithName("Is").WithType(built.Name.Type)
	result.MethodType = built.MethodType
	result.Arguments = args
	if v.addErrors {
		recipego.MaybeAddImport(v, "errors", nil, false)
		v.DoAfterVisit((&recipego.OrderImports{}).Editor())
	}
	row.Decision = "rewritten"
	row.Reason = "Go 1.13+ and resolved os/errors bindings; wrapped/custom-Is behavior intentional"
	if ctx, ok := p.(*recipe.ExecutionContext); ok {
		OsExistenceChecks.InsertRow(ctx, row)
	}
	return &result
}
