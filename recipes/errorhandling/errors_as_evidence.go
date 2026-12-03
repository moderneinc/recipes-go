/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package errorhandling

import (
	"crypto/sha256"
	"go/version"
	"path"
	"strings"

	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
)

// This evidence belongs only to UseErrorsAs. It contains no trees or type
// graphs, and never reads the filesystem: only sources supplied to the run
// establish module and package facts, including supplied build variants.
type errorsAsEvidence struct {
	modules       map[string]errorsAsModule
	files         map[string][32]byte
	unsafeDirs    map[string]string
	untrustedPath bool
}
type errorsAsModule struct{ source, reason string }

func newErrorsAsEvidence() *errorsAsEvidence {
	return &errorsAsEvidence{modules: map[string]errorsAsModule{}, files: map[string][32]byte{}, unsafeDirs: map[string]string{}}
}

// Accept relative slash paths, normalizing harmless '.' components. A parent,
// drive, backslash or absolute path cannot establish module ownership.
func errorsAsPath(p string) (string, bool) {
	if p == "" || strings.ContainsAny(p, "\\:\x00") || strings.HasPrefix(p, "/") {
		return "", false
	}
	for _, part := range strings.Split(p, "/") {
		if part == ".." {
			return "", false
		}
	}
	p = path.Clean(p)
	return p, p != "."
}
func (a *errorsAsEvidence) module(sourcePath, source string, parseError bool) {
	p, ok := errorsAsPath(sourcePath)
	if !ok {
		a.untrustedPath = true
		return
	}
	if path.Base(p) != "go.mod" {
		return
	}
	dir := path.Dir(p)
	reason := ""
	f, err := modfile.Parse(p, []byte(source), nil)
	if parseError || err != nil || f == nil || f.Module == nil || module.CheckImportPath(f.Module.Mod.Path) != nil {
		reason = "owning go.mod is malformed or unresolved"
	} else {
		minimum := "1.16" // Go's implicit version for an actual module without a go directive.
		if f.Go != nil {
			minimum = f.Go.Version
		}
		if !version.IsValid("go" + minimum) {
			reason = "owning module Go version is unresolved"
		} else if version.Compare("go"+minimum, "go1.13") < 0 {
			reason = "owning module requires Go before 1.13"
		}
	}
	if previous, seen := a.modules[dir]; seen && (previous.source != source || previous.reason != reason) {
		reason = "conflicting owning go.mod evidence"
	}
	a.modules[dir] = errorsAsModule{source, reason}
}
func (a *errorsAsEvidence) reason(sourcePath string) string {
	p, ok := errorsAsPath(sourcePath)
	if !ok || a.untrustedPath {
		return "source paths do not prove module and package ownership"
	}
	if _, seen := a.files[p]; !seen {
		return "source file was not scanned"
	}
	for dir := path.Dir(p); ; dir = path.Dir(dir) {
		if m, ok := a.modules[dir]; ok {
			if m.reason != "" {
				return m.reason
			}
			break
		}
		if dir == "." {
			return "owning go.mod is unknown"
		}
	}
	return a.unsafeDirs[path.Dir(p)]
}

type errorsAsScanner struct {
	visitor.GoVisitor
	acc *errorsAsEvidence
	dir string
}

func (s *errorsAsScanner) PreVisit(t java.Tree, p any) java.Tree {
	if pe, ok := t.(*java.ParseError); ok {
		if path.Base(pe.SourcePath) != "go.mod" && !strings.HasSuffix(pe.SourcePath, ".go") {
			return t
		}
		name, valid := errorsAsPath(pe.SourcePath)
		if !valid {
			s.acc.untrustedPath = true
			return t
		}
		if path.Base(name) == "go.mod" {
			s.acc.module(name, pe.Text, true)
		} else if strings.HasSuffix(name, ".go") {
			s.dir = path.Dir(name)
			s.block("package contains unparsed Go source")
		}
	}
	return t
}
func (s *errorsAsScanner) VisitGoMod(gm *golang.GoMod, p any) java.Tree {
	s.acc.module(gm.SourcePath, printer.PrintGoMod(gm), false)
	return gm
}
func (s *errorsAsScanner) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	name, valid := errorsAsPath(cu.SourcePath)
	if !valid {
		s.acc.untrustedPath = true
		return cu
	}
	s.dir = path.Dir(name)
	source := sha256.Sum256([]byte(printer.Print(cu)))
	if old, seen := s.acc.files[name]; seen && old != source {
		s.block("conflicting package source evidence")
	}
	s.acc.files[name] = source
	if cu.PackageDecl == nil || cu.PackageDecl.Element == nil {
		s.block("package declaration is unresolved")
	}
	return s.GoVisitor.VisitCompilationUnit(cu, p)
}
func (s *errorsAsScanner) block(reason string) {
	// Deterministic when files are scanned in a different order.
	old := s.acc.unsafeDirs[s.dir]
	if old == "" || reason < old {
		s.acc.unsafeDirs[s.dir] = reason
	}
}
func (s *errorsAsScanner) VisitImport(i *java.Import, p any) java.J {
	alias := ""
	if i.Alias != nil && i.Alias.Element != nil {
		alias = i.Alias.Element.Name
	}
	switch {
	case alias == ".":
		s.block("dot import prevents proof of errors qualifier binding")
	case i.Path() == "errors" && alias != "" && alias != "errors":
		s.block("aliased errors import is unsupported")
	case alias == "errors" && i.Path() != "errors":
		s.block("errors qualifier is bound to another import")
	}
	// Import path and alias identifiers are not lexical references.
	return i
}
func (s *errorsAsScanner) VisitIdentifier(i *java.Identifier, p any) java.J {
	if i.Name == "errors" {
		// Permit only resolved references to the stdlib package. Any local,
		// parameter, type, field, or package declaration of that spelling holds
		// the directory, even in a mutually exclusive supplied build variant.
		if i.FieldType != nil || !matcher.IsOfClassType(i.Type, "errors") {
			s.block("errors qualifier may be shadowed in supplied package sources")
		}
	}
	return s.GoVisitor.VisitIdentifier(i, p)
}
