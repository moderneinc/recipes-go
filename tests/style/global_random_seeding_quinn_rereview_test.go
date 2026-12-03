/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style_test

import (
	"fmt"
	goparser "go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/moderneinc/recipes-go/recipes/style"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
	"github.com/stretchr/testify/require"
)

func quinnOrderedComments(t *testing.T, source string) []string {
	t.Helper()
	f, err := goparser.ParseFile(token.NewFileSet(), "main.go", source, goparser.ParseComments)
	require.NoError(t, err)
	var comments []string
	for _, group := range f.Comments {
		for _, comment := range group.List {
			comments = append(comments, comment.Text)
		}
	}
	return comments
}

// The native parser is the independent ordering oracle; do not infer ordering
// from the SDK visitor or its storage locations. Exercise each layout at list
// boundaries and beside a call that must retain its own comma and comments.
func TestQuinnSeedRereviewCommentOrdering(t *testing.T) {
	layouts := map[string]string{
		"selectors":        `/*01*/rand /*02*/ . /*03*/ Seed /*04*/ (/*05*/time /*06*/ . /*07*/ Now /*08*/ (/*09*/) /*10*/ . /*11*/ UnixNano /*12*/ (/*13*/) /*14*/, /*15*/ /*16*/)/*17*/`,
		"lines":            "//01\nrand.Seed(//02\ntime.Now(//03\n)./*04*/UnixNano(//05\n)/*06*/,//07\n/*08*/\n//09\n) //10\n",
		"multiline blocks": "/*01\n02*/rand.Seed(time.Now(/*03\n04*/).UnixNano(/*05\n06*/) /*07 08*/, /*09\n10*/ /*11*/)",
	}
	contexts := map[string]string{
		"last statement":    "func f() {\n%s\n//end\n}",
		"switch boundary":   "func f() { switch 1 { case 1:\n%s\n/*fall*/fallthrough\ndefault: println(1) } }",
		"select boundary":   "func f(ch chan int) { select { case ch <- 1:\n%s\n/*next*/default: } }",
		"adjacent retained": "func f() {\n%s\n/*held*/rand.Seed(42, /*held-comma*/)\n/*next*/rand.Seed(time.Now().UnixNano(), /*next-comma*/)\n//end\n}",
	}
	for layout, call := range layouts {
		for context, body := range contexts {
			t.Run(layout+"/"+context, func(t *testing.T) {
				source := "package main\nimport (\"math/rand\"; \"time\")\n" + fmt.Sprintf(body, call) + "\n"
				quinnTypeCheck(t, source)
				after := quinnSeedRewrite(t, source)
				quinnTypeCheck(t, after)
				require.Equal(t, quinnOrderedComments(t, source), quinnOrderedComments(t, after), "output:\n%s", after)
				require.Equal(t, after, quinnSeedRewrite(t, after))
				if context == "adjacent retained" {
					require.Equal(t, 1, strings.Count(after, "rand.Seed"))
					require.Contains(t, after, "rand.Seed(42, /*held-comma*/)")
				} else {
					require.NotContains(t, after, "Seed")
				}
			})
		}
	}
}

type quinnSeedNodes struct {
	visitor.GoVisitor
	calls   []*java.MethodInvocation
	empties map[uuid.UUID]*java.Empty
}

func (v *quinnSeedNodes) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	if mi.Name.Name == "Seed" {
		v.calls = append(v.calls, mi)
	}
	return v.GoVisitor.VisitMethodInvocation(mi, p)
}

func (v *quinnSeedNodes) VisitEmpty(e *java.Empty, p any) java.J {
	v.empties[e.ID] = e
	return e
}

// Validate node metadata independently of text printing. Opaque markers must
// survive in order; the comma marker must disappear without altering the input
// markers' shared backing, whether it is first, middle, last or the only marker.
func TestQuinnSeedRereviewMarkerIntegrity(t *testing.T) {
	for _, position := range []string{"only", "first", "middle", "last", "no comma"} {
		t.Run(position, func(t *testing.T) {
			commaSource := ", /*after-comma*/"
			if position == "no comma" {
				commaSource = ""
			}
			source := "package main\nimport (\"math/rand\"; \"time\")\nfunc f() { rand.Seed(/*argument*/time.Now().UnixNano()/*before-comma*/" + commaSource + ") }\n"
			cu, err := parser.NewGoParser().Parse("app/main.go", source)
			require.NoError(t, err)
			nodes := visitor.Init(&quinnSeedNodes{empties: map[uuid.UUID]*java.Empty{}})
			nodes.Visit(cu, nil)
			require.Len(t, nodes.calls, 1)
			call := nodes.calls[0]
			m1 := java.GenericMarker{Ident: uuid.New(), JavaType: "review.First", Data: map[string]any{"value": "first"}}
			m2 := java.GenericMarker{Ident: uuid.New(), JavaType: "review.Second", Data: map[string]any{"value": "second"}}
			var expected []java.Marker
			entries := make([]java.Marker, 0, 8)
			if position == "no comma" {
				entries = append(entries, m1, m2)
			} else {
				comma := java.FindMarker[golang.TrailingComma](call.Markers)
				require.NotNil(t, comma)
				switch position {
				case "only":
					entries = append(entries, *comma)
				case "first":
					entries = append(entries, *comma, m1, m2)
				case "middle":
					entries = append(entries, m1, *comma, m2)
				case "last":
					entries = append(entries, m1, m2, *comma)
				}
			}
			if position != "only" {
				expected = []java.Marker{m1, m2}
			}
			call.Markers = java.MakeMarkers(uuid.New(), entries)
			originalMarkers := call.Markers
			originalEntries := append([]java.Marker(nil), entries...)
			require.Equal(t, source, printer.Print(cu))
			gm, err := parser.ParseGoModFile("app/go.mod", "module example.com/app\n\ngo 1.24\n")
			require.NoError(t, err)
			r := &style.RemoveDeprecatedRandSeed{}
			ctx := recipe.NewExecutionContext()
			acc := r.InitialValue(ctx)
			scan := r.Scanner(acc)
			scan.Visit(gm, ctx)
			scan.Visit(cu, ctx)
			edit := r.EditorWithData(acc)
			after := visitor.DrainAfterVisits(edit, edit.Visit(cu, ctx), ctx)
			found := visitor.Init(&quinnSeedNodes{empties: map[uuid.UUID]*java.Empty{}})
			found.Visit(after, nil)
			replacement := found.empties[call.ID]
			require.NotNil(t, replacement, "statement identity must survive")
			require.False(t, java.HasMarker[golang.TrailingComma](replacement.Markers))
			require.Equal(t, expected, replacement.Markers.Entries())
			if len(expected) > 0 {
				require.Equal(t, originalMarkers.GetID(), replacement.Markers.GetID())
			}
			require.Same(t, originalMarkers, call.Markers)
			require.Equal(t, originalEntries, call.Markers.Entries())
			require.Equal(t, source, printer.Print(cu))
			output := printer.Print(after)
			quinnTypeCheck(t, output)
			require.Equal(t, quinnOrderedComments(t, source), quinnOrderedComments(t, output))
		})
	}
}
