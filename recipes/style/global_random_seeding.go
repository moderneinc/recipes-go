/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style

import (
	"path"
	"strconv"
	"strings"

	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

var (
	globalSeedMatcher = matcher.NewMethodMatcher("math/rand Seed(..)")
	timeNowMatcher    = matcher.NewMethodMatcher("time Now()")
	unixNanoMatcher   = matcher.NewMethodMatcher("time.Time UnixNano()")
	setenvMatcher     = matcher.NewMethodMatcher("os Setenv(..)")
)

type seedModule struct {
	version string
	debug   bool
}
type seedAcc struct {
	modules    map[string]seedModule
	debugFiles map[string]bool
	dotFiles   map[string]bool
}

func newSeedAcc() *seedAcc {
	return &seedAcc{modules: map[string]seedModule{}, debugFiles: map[string]bool{}, dotFiles: map[string]bool{}}
}
func seedScanner(acc any) recipe.TreeVisitor {
	return visitor.Init(&globalSeedScanner{acc: acc.(*seedAcc)})
}

type globalSeedScanner struct {
	visitor.GoVisitor
	acc        *seedAcc
	sourcePath string
}

func (v *globalSeedScanner) VisitGoMod(gm *golang.GoMod, p any) java.Tree {
	m := seedModule{}
	for _, rp := range gm.Statements {
		switch d := rp.Element.(type) {
		case *golang.GoModDirective:
			if d.Keyword == "go" && len(d.Values) == 1 {
				m.version = d.Values[0].Text
			}
			if d.Keyword == "godebug" {
				for _, value := range d.Values {
					m.debug = m.debug || seedDebugOverride(value.Text)
				}
			}
		case *golang.GoModBlock:
			if d.Keyword == "godebug" {
				for _, entry := range d.Entries {
					if line, ok := entry.Element.(*golang.GoModDirective); ok {
						for _, value := range line.Values {
							m.debug = m.debug || seedDebugOverride(value.Text)
						}
					}
				}
			}
		}
	}
	v.acc.modules[path.Dir(gm.SourcePath)] = m
	return gm
}
func (v *globalSeedScanner) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	v.sourcePath = cu.SourcePath
	// Dependency configuration is not configuration for the owning application.
	if seedVendored(cu.SourcePath) {
		return cu
	}
	if cu.Imports != nil {
		for _, rp := range cu.Imports.Elements {
			imp := rp.Element
			if imp.Alias != nil && imp.Alias.Element.Name == "." && imp.Path() == "math/rand" {
				v.acc.dotFiles[cu.SourcePath] = true
			}
		}
	}
	return v.GoVisitor.VisitCompilationUnit(cu, p)
}
func (v *globalSeedScanner) VisitSpace(space java.Space, p any) java.Space {
	for _, comment := range space.Comments() {
		if !comment.Multiline && strings.HasPrefix(comment.Text, "go:debug ") && seedDebugOverride(strings.TrimPrefix(comment.Text, "go:debug ")) {
			v.acc.debugFiles[v.sourcePath] = true
		}
	}
	return space
}
func (v *globalSeedScanner) VisitAnnotation(a *java.Annotation, p any) java.J {
	a = v.GoVisitor.VisitAnnotation(a, p).(*java.Annotation)
	name, ok := a.AnnotationType.(*java.Identifier)
	if ok && name.Name == "go:debug" && a.Arguments != nil {
		for _, rp := range a.Arguments.Elements {
			if lit, ok := rp.Element.(*java.Literal); ok && seedDebugOverride(lit.Source) {
				v.acc.debugFiles[v.sourcePath] = true
			}
		}
	}
	return a
}
func (v *globalSeedScanner) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	mi = v.GoVisitor.VisitMethodInvocation(mi, p).(*java.MethodInvocation)
	// testing.T/B/F promote Setenv from testing.common.
	testingSetenv := mi.MethodType != nil && mi.Name.Name == "Setenv" && strings.HasPrefix(java.FQNOf(mi.MethodType.DeclaringType), "testing.")
	if !(typedSeedMatch(setenvMatcher, mi) || testingSetenv) || len(mi.Arguments.Elements) != 2 {
		return mi
	}
	key, knownKey := seedString(mi.Arguments.Elements[0].Element)
	value, knownValue := seedString(mi.Arguments.Elements[1].Element)
	if !knownKey || key == "GODEBUG" && (!knownValue || seedDebugOverride(value)) {
		v.acc.debugFiles[v.sourcePath] = true
	}
	return mi
}
func seedString(e java.Expression) (string, bool) {
	lit, ok := e.(*java.Literal)
	if !ok {
		return "", false
	}
	value, err := strconv.Unquote(lit.Source)
	return value, err == nil
}
func seedDebugOverride(value string) bool {
	for _, setting := range strings.Split(strings.TrimSpace(value), ",") {
		key, value, ok := strings.Cut(strings.TrimSpace(setting), "=")
		if ok && ((key == "randautoseed" || key == "randseednop") && value == "0" || key == "default") {
			return true
		}
	}
	return false
}
func seedVendored(file string) bool { return strings.Contains("/"+file, "/vendor/") }
func (a *seedAcc) module(file string) (string, seedModule, bool) {
	best := ""
	for dir := range a.modules {
		if (dir == "." || strings.HasPrefix(file, dir+"/")) && (best == "" || len(dir) > len(best)) {
			best = dir
		}
	}
	m, ok := a.modules[best]
	return best, m, ok
}
func (a *seedAcc) reason(file string) (string, string) {
	dir, m, ok := a.module(file)
	if a.dotFiles[file] {
		return m.version, "dot import requires separate import-usage review"
	}
	if !ok {
		return "", "module version unavailable"
	}
	fields := strings.Split(m.version, ".")
	if len(fields) < 2 {
		return m.version, "module version unavailable"
	}
	major, err1 := strconv.Atoi(fields[0])
	minor, err2 := strconv.Atoi(fields[1])
	if err1 != nil || err2 != nil {
		return m.version, "module version unavailable"
	}
	if major < 1 || major == 1 && minor < 20 {
		return m.version, "module targets Go before 1.20"
	}
	if m.debug {
		return m.version, "module GODEBUG compatibility override"
	}
	for file := range a.debugFiles {
		if owner, _, ok := a.module(file); ok && owner == dir {
			return m.version, "visible runtime or go:debug compatibility override"
		}
	}
	return m.version, ""
}
func typedSeedMatch(m *matcher.MethodMatcher, mi *java.MethodInvocation) bool {
	return mi.MethodType != nil && m.MatchesMethod(mi.MethodType) && m.Matches(mi)
}
func isClockSeed(mi *java.MethodInvocation) bool {
	if len(mi.Arguments.Elements) != 1 {
		return false
	}
	nano, ok := mi.Arguments.Elements[0].Element.(*java.MethodInvocation)
	if !ok || !typedSeedMatch(unixNanoMatcher, nano) || nano.Select == nil {
		return false
	}
	now, ok := nano.Select.Element.(*java.MethodInvocation)
	return ok && typedSeedMatch(timeNowMatcher, now)
}

// Parent kind alone is insufficient: a call may be a case expression rather
// than its body. Only the actual statement-list slots can become Empty.
func seedStatement(c *visitor.Cursor, mi *java.MethodInvocation) bool {
	if c == nil || c.Parent() == nil {
		return false
	}
	switch parent := c.Parent().Value().(type) {
	case *java.Block:
		for _, rp := range parent.Statements {
			if rp.Element == mi {
				return true
			}
		}
	case *java.Case:
		for _, rp := range parent.Body.Elements {
			if rp.Element == mi {
				return true
			}
		}
	case *golang.CommClause:
		for _, rp := range parent.Body {
			if rp.Element == mi {
				return true
			}
		}
	}
	return false
}
func seedDecision(acc *seedAcc, file string, mi *java.MethodInvocation, c *visitor.Cursor) (version, kind, reason string) {
	version, reason = acc.reason(file)
	kind = "deliberate or unknown seed expression"
	if isClockSeed(mi) {
		kind = "time.Now().UnixNano()"
	} else {
		return version, kind, "seed argument must be preserved"
	}
	if seedVendored(file) {
		return version, kind, "vendored dependency"
	}
	if !seedStatement(c, mi) {
		return version, kind, "call is not a standalone statement"
	}
	return version, kind, reason
}
