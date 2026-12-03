/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package errorhandling_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/moderneinc/recipes-go/recipes/errorhandling"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

const wrapConstructorSource = `package main
import ("fmt"; "errors")
func f() error { return fmt.Errorf("%w", errors.New("x")) }
var _ = fmt.Sprint
`

func wrapParse(t *testing.T, path, src string) *golang.CompilationUnit {
	t.Helper()
	cu, err := parser.NewGoParser().Parse(path, src)
	if err != nil {
		t.Fatal(err)
	}
	return cu
}
func wrapModule(t *testing.T, path, src string) *golang.GoMod {
	t.Helper()
	gm, err := parser.ParseGoModFile(path, src)
	if err != nil {
		t.Fatal(err)
	}
	return gm
}
func wrapPass(t *testing.T, ctx *recipe.ExecutionContext, scanned, current java.Tree, mods ...*golang.GoMod) java.Tree {
	t.Helper()
	r := &errorhandling.SimplifyRedundantErrorWrap{}
	a := r.InitialValue(ctx)
	s := r.Scanner(a)
	// Source first: scanning order is deliberately not module-first.
	s.Visit(scanned, ctx)
	for _, gm := range mods {
		s.Visit(gm, ctx)
	}
	v := r.EditorWithData(a)
	for _, gm := range mods {
		if v.Visit(gm, ctx) != gm {
			t.Fatal("module changed")
		}
	}
	out := v.Visit(current, ctx)
	return visitor.DrainAfterVisits(v, out, ctx)
}
func wrapRows(t *testing.T, ctx *recipe.ExecutionContext) []map[string]string {
	t.Helper()
	v, ok := ctx.GetMessage(recipe.DataTableStoreKey)
	if !ok {
		return nil
	}
	rows := v.(recipe.DataTableStore).GetRows("org.openrewrite.golang.table.ErrorWrapHeldConversions", "")
	data, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	var result []map[string]string
	if err = json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestSimplifyRedundantErrorWrapModuleEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, path string
		mods       [][2]string
		reason     string
		change     bool
	}{
		{"root", "main.go", [][2]string{{"go.mod", "module example.com/m\ngo 1.13\n"}}, "", true},
		{"colocated nested", "sub/main.go", [][2]string{{"sub/go.mod", "module example.com/sub\ngo 1.13\n"}}, "", true},
		{"unknown", "main.go", nil, "unproved", false},
		{"ancestor only", "sub/main.go", [][2]string{{"go.mod", "module example.com/m\ngo 1.25\n"}}, "unproved", false},
		{"sibling module", "b/main.go", [][2]string{{"a/go.mod", "module example.com/a\ngo 1.25\n"}}, "unproved", false},
		{"noncanonical source", "a/../main.go", [][2]string{{"go.mod", "module example.com/m\ngo 1.25\n"}}, "unproved", false},
		{"unknown source path", "", [][2]string{{"go.mod", "module example.com/m\ngo 1.25\n"}}, "unproved", false},
		{"noncanonical module", "main.go", [][2]string{{"a/../go.mod", "module example.com/m\ngo 1.25\n"}}, "unproved", false},
		{"old nested", "sub/main.go", [][2]string{{"go.mod", "module example.com/m\ngo 1.25\n"}, {"sub/go.mod", "module example.com/sub\ngo 1.12\n"}}, "before 1.13", false},
		{"omitted", "main.go", [][2]string{{"go.mod", "module example.com/m\n"}}, "", true},
		{"missing module directive", "main.go", [][2]string{{"go.mod", "go 1.25\n"}}, "incomplete", false},
		{"conflicting", "main.go", [][2]string{{"go.mod", "module example.com/m\ngo 1.25\n"}, {"go.mod", "module example.com/m\ngo 1.12\n"}}, "conflicting", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cu := wrapParse(t, "main.go", wrapConstructorSource)
			cu.SourcePath = tc.path
			var mods []*golang.GoMod
			for _, m := range tc.mods {
				mods = append(mods, wrapModule(t, m[0], m[1]))
			}
			ctx := recipe.NewExecutionContext()
			out := wrapPass(t, ctx, cu, cu, mods...)
			if (out != cu) != tc.change {
				t.Fatalf("changed=%v want %v: %s", out != cu, tc.change, printer.Print(out))
			}
			rows := wrapRows(t, ctx)
			if tc.change {
				if len(rows) != 0 {
					t.Fatalf("false holds: %v", rows)
				}
			} else if len(rows) != 1 || !strings.Contains(rows[0]["Reason"], tc.reason) {
				t.Fatalf("wrong hold: %v", rows)
			}
		})
	}
	// Malformed current module LST, despite a previously valid parse marker.
	cu := wrapParse(t, "main.go", wrapConstructorSource)
	gm := wrapModule(t, "go.mod", "module example.com/m\ngo 1.25\n")
	gm.Statements[1].Element.(*golang.GoModDirective).Values[0].Text = "nonsense"
	ctx := recipe.NewExecutionContext()
	if out := wrapPass(t, ctx, cu, cu, gm); out != cu {
		t.Fatal("malformed module was accepted")
	}
	if rows := wrapRows(t, ctx); len(rows) != 1 || !strings.Contains(rows[0]["Reason"], "malformed") {
		t.Fatal(rows)
	}
}

func TestSimplifyRedundantErrorWrapCurrentTreeAndRows(t *testing.T) {
	gm := wrapModule(t, "go.mod", "module example.com/m\ngo 1.25\n")
	scanned := wrapParse(t, "main.go", wrapConstructorSource)
	// A preceding edit has replaced the constructor with an arbitrary error call.
	// No cached origin or non-nil conclusion from scanning may authorize removal.
	current := wrapParse(t, "main.go", `package main
import "fmt"
func source() error {return nil}
func f() error {return fmt.Errorf("%w",source())}
`)
	ctx := recipe.NewExecutionContext()
	out := wrapPass(t, ctx, scanned, current, gm)
	if out != current {
		t.Fatal("stale scanned source authorized a rewrite")
	}
	if second := wrapPass(t, ctx, out, out, gm); second != out {
		t.Fatal("held tree changed")
	}
	if rows := wrapRows(t, ctx); len(rows) != 1 || !strings.Contains(rows[0]["Reason"], "callback") {
		t.Fatalf("want one row per context: %v", rows)
	}
	// No held rows for fake methods, format strings with context, or consumed
	// wrappers; the retained inner unsafe wrapper is one genuine held candidate.
	for _, tc := range []struct {
		src   string
		holds int
	}{
		{`package main
import "errors"
type fake struct{}
func(fake) Errorf(string,error)error{return errors.New("fake")}
func f()error{fmt:=fake{};return fmt.Errorf("%w",errors.New("x"))}
`, 0},
		{`package main
import "fmt"
func f(e error)error{return fmt.Errorf("context: %w",e)}
`, 0},
		{strings.Replace(wrapConstructorSource, `errors.New("x")`, `fmt.Errorf("%w",errors.New("x"))`, 1), 0},
		{`package main
import "fmt"
func f(e error)error{return fmt.Errorf("%w",fmt.Errorf("%w",e))}
`, 1},
	} {
		ctx := recipe.NewExecutionContext()
		cu := wrapParse(t, "main.go", tc.src)
		out := wrapPass(t, ctx, cu, cu, gm)
		if second := wrapPass(t, ctx, out, out, gm); second != out {
			t.Fatal("same-tree second cycle changed")
		}
		if len(wrapRows(t, ctx)) != tc.holds {
			t.Fatalf("false or duplicate holds: %v", wrapRows(t, ctx))
		}
		fresh := wrapParse(t, "main.go", printer.Print(out))
		ctx2 := recipe.NewExecutionContext()
		if next := wrapPass(t, ctx2, fresh, fresh, gm); next != fresh {
			t.Fatal("fresh-tree second cycle changed")
		}
	}
	// A resolved-looking qualifier without a resolved signature is not enough.
	cu := wrapParse(t, "main.go", wrapConstructorSource)
	visitor.Init(&wrapClearMethods{}).Visit(cu, nil)
	ctx = recipe.NewExecutionContext()
	if out := wrapPass(t, ctx, cu, cu, gm); out != cu || len(wrapRows(t, ctx)) != 0 {
		t.Fatal("unresolved call matched")
	}
}

type wrapClearMethods struct{ visitor.GoVisitor }

func (v *wrapClearMethods) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	mi.MethodType = nil
	return v.GoVisitor.VisitMethodInvocation(mi, p)
}

func TestSimplifyRedundantErrorWrapStaticAttribution(t *testing.T) {
	// Existing constructor subtrees keep both call and variable reference metadata.
	src := strings.Replace(wrapConstructorSource, `errors.New("x")`, `errors.New(message)`, 1) + "var message = \"x\"\n"
	cu := wrapParse(t, "main.go", src)
	gm := wrapModule(t, "go.mod", "module example.com/m\ngo 1.25\n")
	out := wrapPass(t, recipe.NewExecutionContext(), cu, cu, gm)
	if out == cu {
		t.Fatal("expected a nonempty positive")
	}
	fresh := wrapParse(t, "main.go", printer.Print(out))
	a, b := &wrapTypes{}, &wrapTypes{}
	visitor.Init(a).Visit(out, nil)
	visitor.Init(b).Visit(fresh, nil)
	if !reflect.DeepEqual(a.rows, b.rows) {
		t.Fatalf("generated attribution differs from compiler reparse:\n%v\n%v", a.rows, b.rows)
	}
}

type wrapTypes struct {
	visitor.GoVisitor
	rows []string
}

func (v *wrapTypes) VisitIdentifier(i *java.Identifier, p any) java.J {
	row := i.Name + ":" + wrapTypeName(i.Type)
	if i.FieldType != nil {
		row += ":" + i.FieldType.Name + ":owner=" + wrapTypeName(i.FieldType.Owner) + ":type=" + wrapTypeName(i.FieldType.Type)
	}
	v.rows = append(v.rows, row)
	return v.GoVisitor.VisitIdentifier(i, p)
}
func (v *wrapTypes) VisitMethodInvocation(m *java.MethodInvocation, p any) java.J {
	row := m.Name.Name
	if m.MethodType != nil {
		row += ":" + wrapTypeName(m.MethodType.DeclaringType) + ":" + wrapTypeName(m.MethodType.ReturnType)
	}
	v.rows = append(v.rows, row)
	return v.GoVisitor.VisitMethodInvocation(m, p)
}
func wrapTypeName(t java.JavaType) string {
	if t == nil {
		return "nil"
	}
	if m, ok := t.(*java.JavaTypeMethod); ok {
		return wrapTypeName(m.DeclaringType) + "." + m.Name + "->" + wrapTypeName(m.ReturnType)
	}
	if f, ok := t.(java.FullyQualified); ok {
		return f.GetFullyQualifiedName()
	}
	return reflect.TypeOf(t).String()
}

func TestSimplifyRedundantErrorWrapInferredFmtType(t *testing.T) {
	for _, use := range []string{"value := makeStringer(); _ = value", "_ = makeStringer().String()"} {
		t.Run(use, func(t *testing.T) {
			source := "package main\nimport (\"fmt\"; \"errors\")\nfunc work() error { " + use + "; return fmt.Errorf(\"%w\", errors.New(\"x\")) }\n"
			sibling := `package main
import "fmt"
type text string
func (t text) String() string { return string(t) }
func makeStringer() fmt.Stringer { return text("x") }
`
			cus, err := parser.NewGoParser().ParsePackage([]parser.FileInput{{Path: "main.go", Content: source}, {Path: "helper.go", Content: sibling}})
			if err != nil {
				t.Fatal(err)
			}
			ctx := recipe.NewExecutionContext()
			out := wrapPass(t, ctx, cus[0], cus[0], wrapModule(t, "go.mod", "module example.com/app\ngo 1.13\n"))
			if printer.Print(out) != source {
				t.Fatalf("inferred type is not an import use: %s", printer.Print(out))
			}
			rows := wrapRows(t, ctx)
			if len(rows) != 1 || !strings.Contains(rows[0]["Reason"], "type") {
				t.Fatalf("missing held type evidence: %v", rows)
			}
		})
	}
}
