/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package errorhandling

import (
	"go/version"
	"path"
	"strconv"
	"strings"
	"sync"

	"github.com/moderneinc/recipes-go/recipes/internal/lstutil"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	recipegolang "github.com/openrewrite/rewrite/rewrite-go/pkg/recipe/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
	"golang.org/x/mod/modfile"
)

var errorWrapFmt = matcher.NewMethodMatcher("fmt Errorf(..)")
var errorWrapNew = matcher.NewMethodMatcher("errors New(string)")

// SimplifyRedundantErrorWrap removes a wrapper only around an immediately
// constructed, non-nil standard-library error with immutable, callback-free text.
// Wrapper identity, dynamic type and one or more Unwrap layers intentionally change.
type SimplifyRedundantErrorWrap struct{ recipe.ScanningBase }

func (r *SimplifyRedundantErrorWrap) Name() string {
	return "org.openrewrite.golang.codequality.SimplifyRedundantErrorWrap"
}
func (r *SimplifyRedundantErrorWrap) DisplayName() string { return "Simplify redundant error wrap" }
func (r *SimplifyRedundantErrorWrap) Description() string {
	return "Remove context-free fmt.Errorf wrappers in direct returns around resolved errors.New or fmt.Errorf constructors. Preserve message evaluation and callbacks inside the constructor. Require an owning module minimum of Go 1.13; hold uncertain origins, contexts and module evidence for review. Wrapper identity, dynamic type and Unwrap depth intentionally change."
}
func (r *SimplifyRedundantErrorWrap) Tags() []string { return []string{"error-handling"} }

type errorWrapHeldRow struct{ SourcePath, Expression, Reason string }

var errorWrapHeldTable = recipe.NewDataTable[errorWrapHeldRow](
	"org.openrewrite.golang.table.ErrorWrapHeldConversions", "Held redundant error wraps", "Context-free standard-library wrappers requiring review.",
	[]recipe.ColumnDescriptor{
		{Name: "sourcePath", DisplayName: "Source path", Description: "File containing the wrapper.", Type: "String"},
		{Name: "expression", DisplayName: "Expression", Description: "Original wrapper expression.", Type: "String"},
		{Name: "reason", DisplayName: "Reason", Description: "Why automatic removal is not proved safe.", Type: "String"},
	})

func (r *SimplifyRedundantErrorWrap) DataTables() []recipe.DataTableDescriptor {
	return []recipe.DataTableDescriptor{errorWrapHeldTable.Descriptor()}
}

type errorWrapModule struct{ text, reason string }
type errorWrapEvidence struct {
	modules  map[string]errorWrapModule
	reported *sync.Map
}

func (r *SimplifyRedundantErrorWrap) InitialValue(ctx *recipe.ExecutionContext) any {
	return &errorWrapEvidence{modules: map[string]errorWrapModule{}, reported: errorWrapReported(ctx)}
}

// This audit-only set is context-local, intentionally surviving recipe cycles.
// It carries no source/module proof and cannot authorize an edit.
func errorWrapReported(ctx *recipe.ExecutionContext) *sync.Map {
	const key = "org.openrewrite.golang.ErrorWrapHeldConversions.reported"
	if prior, ok := ctx.GetMessage(key); ok {
		return prior.(*sync.Map)
	}
	reported := &sync.Map{}
	ctx.PutMessage(key, reported)
	return reported
}

func (r *SimplifyRedundantErrorWrap) Scanner(a any) recipe.TreeVisitor {
	return visitor.Init(&errorWrapScanner{evidence: a.(*errorWrapEvidence)})
}
func (r *SimplifyRedundantErrorWrap) EditorWithData(a any) recipe.TreeVisitor {
	return visitor.Init(&simplifyRedundantErrorWrapVisitor{evidence: a.(*errorWrapEvidence)})
}

// Direct Editor users have no scanned module evidence and must hold candidates.
func (r *SimplifyRedundantErrorWrap) Editor() recipe.TreeVisitor {
	return visitor.Init(&simplifyRedundantErrorWrapVisitor{})
}

type errorWrapScanner struct {
	visitor.GoVisitor
	evidence *errorWrapEvidence
}

func (v *errorWrapScanner) VisitGoMod(gm *golang.GoMod, p any) java.Tree {
	if !errorWrapPath(gm.SourcePath) || path.Base(gm.SourcePath) != "go.mod" {
		return gm
	}
	text := printer.Print(gm)
	entry := errorWrapModule{text: text}
	f, err := modfile.Parse(gm.SourcePath, []byte(text), nil)
	switch {
	case err != nil || f.Module == nil || f.Module.Mod.Path == "":
		entry.reason = "malformed or incomplete owning go.mod"
	default:
		minimum := "1.16" // A valid omitted directive has this specified default.
		if f.Go != nil {
			minimum = f.Go.Version
		}
		if !version.IsValid("go" + minimum) {
			entry.reason = "invalid owning-module Go version"
		} else if version.Compare("go"+minimum, "go1.13") < 0 {
			entry.reason = "owning module permits Go before 1.13, where %w has different semantics"
		}
	}
	key := path.Dir(gm.SourcePath)
	if old, exists := v.evidence.modules[key]; exists && (old.text != text || old.reason == "conflicting owning-module evidence") {
		entry.reason = "conflicting owning-module evidence"
	}
	v.evidence.modules[key] = entry
	return gm
}
func errorWrapPath(p string) bool {
	return p != "" && p == path.Clean(p) && !strings.Contains(p, "\\") && p != ".." && !strings.HasPrefix(p, "../")
}

type simplifyRedundantErrorWrapVisitor struct {
	visitor.GoVisitor
	evidence                 *errorWrapEvidence
	sourcePath, sourceReason string
}

func (v *simplifyRedundantErrorWrapVisitor) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	v.sourcePath = cu.SourcePath
	v.sourceReason = "owning go.mod not available in the source directory; module ownership/minimum is unproved"
	// Deliberately require a colocated go.mod. An ancestor alone cannot exclude a
	// missing nested module in an incomplete source set. No filesystem or host Go fallback.
	if errorWrapPath(cu.SourcePath) && v.evidence != nil {
		if m, ok := v.evidence.modules[path.Dir(cu.SourcePath)]; ok {
			v.sourceReason = m.reason
		}
	}
	if v.sourceReason == "" && errorWrapCommentedFmtImport(cu) {
		v.sourceReason = "comments on the fmt import require manual import cleanup"
	}
	out := v.GoVisitor.VisitCompilationUnit(cu, p)
	if out != cu {
		if reason := errorWrapImportCleanupReason(cu, out.(*golang.CompilationUnit)); reason != "" {
			out, v.sourceReason = cu, reason
		} else {
			v.DoAfterVisit(recipe.Service[*recipegolang.ImportService](nil).RemoveUnusedImportsVisitor())
		}
	}
	// Report only candidates remaining after edits. Nested wrappers consumed by a
	// successful collapse must not leave false held rows.
	var reported *sync.Map
	if v.evidence != nil {
		reported = v.evidence.reported
	}
	visitor.Init(&errorWrapReporter{sourcePath: v.sourcePath, sourceReason: v.sourceReason, reported: reported}).Visit(out, p)
	return out
}
func (v *simplifyRedundantErrorWrapVisitor) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	mi = v.GoVisitor.VisitMethodInvocation(mi, p).(*java.MethodInvocation)
	if !errorWrapCandidate(mi) || v.sourceReason != "" {
		return mi
	}
	parent := v.Cursor().Parent()
	if parent == nil {
		return mi
	}
	if _, ok := parent.Value().(*java.Return); !ok {
		return mi
	}
	replacement, _, ok := errorWrapReplacement(mi)
	if !ok {
		return mi
	}
	return replacement
}
func errorWrapResolved(mi *java.MethodInvocation, m *matcher.MethodMatcher) bool {
	return mi != nil && mi.MethodType != nil && matcher.IsError(mi.MethodType.ReturnType) && m.Matches(mi)
}
func errorWrapCandidate(mi *java.MethodInvocation) bool {
	if !errorWrapResolved(mi, errorWrapFmt) || len(mi.Arguments.Elements) != 2 {
		return false
	}
	lit, ok := mi.Arguments.Elements[0].Element.(*java.Literal)
	if !ok {
		return false
	}
	text, err := strconv.Unquote(lit.Source)
	return err == nil && text == "%w"
}
func errorWrapStable(mi *java.MethodInvocation) bool {
	return errorWrapResolved(mi, errorWrapFmt) || (errorWrapResolved(mi, errorWrapNew) && len(mi.Arguments.Elements) == 1)
}
func errorWrapReplacement(mi *java.MethodInvocation) (java.Expression, string, bool) {
	arg, ok := mi.Arguments.Elements[1].Element.(*java.MethodInvocation)
	if !ok || !errorWrapStable(arg) {
		return nil, "operand is not an immediate resolved stdlib constructor; non-nil, stable text and callback behavior are unproved", false
	}
	if errorWrapMarkerComments(mi.Markers) {
		return nil, "comments on the removed trailing comma require manual placement", false
	}
	// Collapse a whole chain now so both same-tree and freshly parsed second
	// cycles are stable. All constructors keep their existing error static type.
	var replacement java.Expression = arg
	if errorWrapCandidate(arg) {
		if deeper, _, safe := errorWrapReplacement(arg); safe {
			replacement = deeper
		}
	}
	c := &errorWrapComments{operand: arg}
	visitor.Init(c).Visit(mi, nil)
	allComments := append(append(append([]java.Comment{}, c.comments...), c.trailing...), replacement.GetPrefix().Comments()...)
	for _, comment := range allComments {
		if !comment.Multiline || strings.ContainsAny(comment.Text+comment.Suffix, "\r\n") {
			return nil, "line-breaking comments on removed wrapper require manual placement", false
		}
	}
	comments := append([]java.Comment{}, c.comments...)
	// The operand's leading comments were excluded by the collector, and belong
	// here once (including comments on any recursively collapsed inner wrapper).
	comments = append(comments, replacement.GetPrefix().Comments()...)
	if len(c.trailing) > 0 {
		if errorWrapMarkerComments(replacement.(*java.MethodInvocation).Markers) {
			return nil, "closing-wrapper comments would precede retained trailing-comma comments", false
		}
		// Keep closing-wrapper comments after the operand's internal comments, inside
		// its closing paren. The constructor and every argument retain their types.
		call := replacement.(*java.MethodInvocation)
		args := call.Arguments
		args.Elements = append([]java.RightPadded[java.Expression]{}, args.Elements...)
		last := len(args.Elements) - 1
		if last < 0 {
			return nil, "constructor argument layout is unsupported", false
		}
		space := args.Elements[last].After
		tail := append(append([]java.Comment{}, space.Comments()...), c.trailing...)
		args.Elements[last].After = java.MakeSpace(tail, space.Whitespace()+" ")
		copy := *call
		copy.Arguments = args
		replacement = &copy
	}
	return lstutil.SetExprPrefix(replacement, java.MakeSpace(comments, mi.Prefix.Whitespace())), "", true
}

// Retain fmt when the SDK cannot safely remove its import declaration.
func errorWrapImportCleanupReason(before, after *golang.CompilationUnit) string {
	if before.Imports == nil {
		return ""
	}
	fmtImports, multipleDeclarations := 0, false
	qualifier := "fmt"
	for _, imp := range before.Imports.Elements {
		if imp.Element.Path() == "fmt" {
			fmtImports++
			if imp.Element.Alias != nil {
				qualifier = imp.Element.Alias.Element.Name
			}
		}
		for _, marker := range imp.Element.Markers.Entries() {
			switch marker.(type) {
			case golang.ImportBlock, *golang.ImportBlock:
				multipleDeclarations = true
			}
		}
	}
	if fmtImports > 1 {
		return "multiple fmt import bindings require manual binding-specific cleanup"
	}
	uses := &errorWrapFmtUses{qualifier: qualifier}
	visitor.Init(uses).Visit(after, nil)
	if uses.shadowed {
		return "shadowed fmt import qualifier requires manual binding-specific cleanup"
	}
	if uses.indirectType {
		return "fmt type attribution does not prove a use of its import binding; manual cleanup is required"
	}
	if uses.found {
		return ""
	}
	for _, imp := range before.Imports.Elements {
		if imp.Element.Path() != "fmt" {
			continue
		}
		if imp.Element.Alias != nil && imp.Element.Alias.Element.Name == "." {
			return "dot-imported fmt has no proved remaining use; manual import cleanup is required"
		}
		if multipleDeclarations {
			return "removing fmt across multiple import declarations requires manual import-boundary cleanup"
		}
	}
	return ""
}

type errorWrapFmtUses struct {
	visitor.GoVisitor
	found, indirectType, shadowed bool
	qualifier                     string
}

func (v *errorWrapFmtUses) VisitImport(imp *java.Import, p any) java.J { return imp }
func (v *errorWrapFmtUses) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	if mi.MethodType != nil && mi.MethodType.DeclaringType != nil {
		owner := mi.MethodType.DeclaringType.GetFullyQualifiedName()
		if owner == "fmt" {
			v.found = true
			if mi.Name.FieldType != nil {
				v.indirectType = true
			}
		}
		if strings.HasPrefix(owner, "fmt.") {
			v.indirectType = true
		}
	}
	return v.GoVisitor.VisitMethodInvocation(mi, p)
}
func (v *errorWrapFmtUses) VisitIdentifier(id *java.Identifier, p any) java.J {
	if id.Name == v.qualifier {
		if fq, ok := id.Type.(java.FullyQualified); !ok || fq.GetFullyQualifiedName() != "fmt" {
			v.shadowed = true
		}
	}
	if mt, ok := id.Type.(*java.JavaTypeMethod); ok && mt.DeclaringType != nil && mt.DeclaringType.GetFullyQualifiedName() == "fmt" {
		if id.FieldType != nil || id.Name != mt.Name {
			v.indirectType = true
		} else {
			v.found = true
		}
	}
	if fq, ok := id.Type.(java.FullyQualified); ok {
		if fq.GetFullyQualifiedName() == "fmt" {
			v.found = true
		}
		if strings.HasPrefix(fq.GetFullyQualifiedName(), "fmt.") {
			v.indirectType = true
		}
	}
	return id
}

func errorWrapCommentedFmtImport(cu *golang.CompilationUnit) bool {
	if cu.Imports == nil {
		return false
	}
	for _, imp := range cu.Imports.Elements {
		if imp.Element.Path() != "fmt" {
			continue
		}
		comments := &errorWrapComments{}
		visitor.Init(comments).Visit(imp.Element, nil)
		if len(comments.comments) > 0 || len(imp.After.Comments()) > 0 ||
			len(cu.Imports.Before.Comments()) > 0 || errorWrapMarkerComments(imp.Element.Markers) ||
			errorWrapMarkerComments(cu.Imports.Markers) {
			return true
		}
	}
	return false
}

// Marker spaces are not traversed by the SDK's ordinary space visitor.
func errorWrapMarkerComments(markers java.Markers) bool {
	for _, marker := range markers.Entries() {
		var spaces []java.Space
		switch m := marker.(type) {
		case golang.TrailingComma:
			spaces = []java.Space{m.Before, m.After}
		case *golang.TrailingComma:
			spaces = []java.Space{m.Before, m.After}
		case golang.GroupedImport:
			spaces = []java.Space{m.Before}
		case *golang.GroupedImport:
			spaces = []java.Space{m.Before}
		case golang.ImportBlock:
			spaces = []java.Space{m.Before, m.GroupedBefore}
		case *golang.ImportBlock:
			spaces = []java.Space{m.Before, m.GroupedBefore}
		}
		for _, space := range spaces {
			if len(space.Comments()) > 0 {
				return true
			}
		}
	}
	return false
}

// Collect only formatting owned by removed nodes, in visitor/source order.
// The preserved constructor subtree retains all its internal comments unchanged.
type errorWrapComments struct {
	visitor.GoVisitor
	operand     *java.MethodInvocation
	comments    []java.Comment
	trailing    []java.Comment
	pastOperand bool
}

func (v *errorWrapComments) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	if mi == v.operand {
		v.pastOperand = true
		return mi
	}
	return v.GoVisitor.VisitMethodInvocation(mi, p)
}
func (v *errorWrapComments) VisitSpace(s java.Space, p any) java.Space {
	if v.pastOperand {
		v.trailing = append(v.trailing, s.Comments()...)
	} else {
		v.comments = append(v.comments, s.Comments()...)
	}
	return s
}

type errorWrapReporter struct {
	visitor.GoVisitor
	sourcePath, sourceReason string
	reported                 *sync.Map
}

func (v *errorWrapReporter) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	v.GoVisitor.VisitMethodInvocation(mi, p)
	if !errorWrapCandidate(mi) {
		return mi
	}
	reason := v.sourceReason
	if reason == "" {
		parent := v.Cursor().Parent()
		if parent == nil {
			reason = "unsupported parent context"
		} else if _, ok := parent.Value().(*java.Return); !ok {
			reason = "only direct return expressions are supported"
		}
	}
	if reason == "" {
		_, reason, _ = errorWrapReplacement(mi)
	}
	if reason == "" {
		reason = "wrapper requires manual review"
	}
	if ctx, ok := p.(*recipe.ExecutionContext); ok {
		key := "error-wrap-held:" + v.sourcePath + ":" + mi.GetID().String()
		if v.reported == nil {
			v.reported = errorWrapReported(ctx)
		}
		_, seen := v.reported.LoadOrStore(key, true)
		if !seen {
			errorWrapHeldTable.InsertRow(ctx, errorWrapHeldRow{v.sourcePath, strings.TrimSpace(printer.Print(mi)), reason})
		}
	}
	return mi
}
