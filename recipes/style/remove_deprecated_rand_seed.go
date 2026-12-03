/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style

import (
	"github.com/moderneinc/recipes-go/diagnostic"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	recipegolang "github.com/openrewrite/rewrite/rewrite-go/pkg/recipe/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// RemoveDeprecatedRandSeed removes only clock-based global seeding on Go 1.20+.
type RemoveDeprecatedRandSeed struct{ recipe.ScanningBase }

func (r *RemoveDeprecatedRandSeed) Name() string {
	return "org.openrewrite.golang.codequality.RemoveDeprecatedRandSeed"
}
func (r *RemoveDeprecatedRandSeed) DisplayName() string {
	return "Remove deprecated clock-based rand.Seed"
}
func (r *RemoveDeprecatedRandSeed) Description() string {
	return "Remove standalone, typed `math/rand.Seed(time.Now().UnixNano())` statements in modules targeting Go 1.20 or later, which seed the global generator automatically by default. Preserve deliberate seeds, other argument evaluation, deferred/concurrent calls, dot imports, vendored code, and modules with visible GODEBUG compatibility overrides. External environment and workspace overrides must be reviewed separately."
}
func (r *RemoveDeprecatedRandSeed) Tags() []string { return []string{"style", "deprecation"} }
func (r *RemoveDeprecatedRandSeed) DiagnosticMappings() []diagnostic.Mapping {
	return []diagnostic.Mapping{{DiagnosticID: "SA1019", Tool: diagnostic.Staticcheck, HasFix: false}}
}
func (r *RemoveDeprecatedRandSeed) InitialValue(*recipe.ExecutionContext) any { return newSeedAcc() }
func (r *RemoveDeprecatedRandSeed) Scanner(acc any) recipe.TreeVisitor        { return seedScanner(acc) }
func (r *RemoveDeprecatedRandSeed) EditorWithData(acc any) recipe.TreeVisitor {
	return visitor.Init(&removeDeprecatedRandSeedVisitor{acc: acc.(*seedAcc)})
}

type removeDeprecatedRandSeedVisitor struct {
	visitor.GoVisitor
	acc        *seedAcc
	sourcePath string
	changed    bool
}

func (v *removeDeprecatedRandSeedVisitor) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	v.sourcePath, v.changed = cu.SourcePath, false
	cu = v.GoVisitor.VisitCompilationUnit(cu, p).(*golang.CompilationUnit)
	if v.changed {
		v.DoAfterVisit((&recipegolang.RemoveUnusedImports{}).Editor())
	}
	return cu
}
func (v *removeDeprecatedRandSeedVisitor) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	original := mi
	mi = v.GoVisitor.VisitMethodInvocation(mi, p).(*java.MethodInvocation)
	if !typedSeedMatch(globalSeedMatcher, mi) {
		return mi
	}
	_, _, reason := seedDecision(v.acc, v.sourcePath, original, v.Cursor())
	if reason != "" {
		return mi
	}
	// Retain comments from the call and its argument as well as the statement's
	// identity and non-syntax markers. The enclosing list retains trailing trivia.
	comments := visitor.Init(&seedComments{})
	comments.Visit(mi, nil)
	prefix := java.EmptySpace
	if len(comments.comments) != 0 {
		prefix = java.MakeSpace(comments.comments, mi.Prefix.Whitespace())
	}
	v.changed = true
	markers := mi.Markers
	if java.HasMarker[golang.TrailingComma](markers) {
		entries := make([]java.Marker, 0, len(markers.Entries())-1)
		for _, marker := range markers.Entries() {
			if _, trailing := marker.(golang.TrailingComma); !trailing {
				entries = append(entries, marker)
			}
		}
		markers = java.MakeMarkers(markers.GetID(), entries)
	}
	return &java.Empty{ID: mi.ID, Prefix: prefix, Markers: markers}
}

type seedComments struct {
	visitor.GoVisitor
	comments []java.Comment
}

func (v *seedComments) VisitSpace(space java.Space, p any) java.Space {
	v.comments = append(v.comments, space.Comments()...)
	return space
}

func (v *seedComments) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	mi = v.GoVisitor.VisitMethodInvocation(mi, p).(*java.MethodInvocation)
	// A call's trailing comma is stored on the invocation, but prints after its
	// arguments. Collect its spaces after visiting children to retain comment order.
	if comma := java.FindMarker[golang.TrailingComma](mi.Markers); comma != nil {
		v.VisitSpace(comma.Before, p)
		v.VisitSpace(comma.After, p)
	}
	return mi
}

func (v *seedComments) VisitMarker(marker java.Marker, p any) java.Marker {
	// SDK versions differ in whether the base marker visitor traverses comma
	// spaces. They belong after the arguments, so collect them only above.
	return marker
}
