/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package performance_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moderneinc/recipes-go/recipes/performance"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

func TestPreferStrconvItoaAnalyzerFixture(t *testing.T) {
	for _, tc := range []struct {
		name, path, comment string
		held                bool
	}{
		{"diagnostic fixture", "testdata/src/example/example.go", `// want "integer formatting"`, true},
		{"block expectation", "testdata/example.go", `/* want "integer formatting" */`, true},
		{"adjacent pattern", "testdata/example.go", `// want"integer formatting"`, true},
		{"offset expectation", "testdata/example.go", `// want+0 "integer formatting"`, true},
		{"comment on comment", "testdata/example.go", `// explanation // want "integer formatting"`, true},
		{"block comment on comment", "testdata/example.go", `/* explanation // want "integer formatting" */`, true},
		{"ordinary source", "example.go", `// want "integer formatting"`, false},
		{"ordinary testdata", "testdata/example.go", "// decimal text", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package example\nimport \"fmt\"\nfunc render() string {\nreturn fmt.Sprintf(\"%d\", 42) " + tc.comment + "\n}\n"
			cu, err := parser.NewGoParser().Parse(tc.path, src)
			if err != nil {
				t.Fatal(err)
			}
			ctx := recipe.NewExecutionContext()
			after := itoaRun(t, []java.Tree{cu}, ctx)[0]
			if (after == cu) != tc.held {
				t.Fatalf("held=%v want %v: %s", after == cu, tc.held, printer.Print(after))
			}
		})
	}
}

// Parse the COMPLETE module, then supply only render.go and go.mod to the
// recipe. This is not partial attribution: the SDK erases the pointer even
// when every original declaration is present during attribution.
func TestPreferStrconvItoaOmittedDeclarations(t *testing.T) {
	for _, tc := range []struct {
		name, decl, expr, sibling, invoke string
		changes                           int
	}{
		{"parameter", "func render(n int) string", "n", "type int = *defs.Int", "n:=7; fmt.Print(len(render(&n))>0)", 0},
		{"alias_chain", "type I = int; type J = I; func render(n J) string", "n", "type int = *defs.Int", "n:=7; fmt.Print(len(render(&n))>0)", 0},
		{"return", "func value() int{return nil}; func render() string", "value()", "type int = *defs.Int", "fmt.Print(len(render())>0)", 0},
		{"field", "type S struct{N int}; func render() string", "S{}.N", "type int = *defs.Int", "fmt.Print(len(render())>0)", 0},
		{"composite", "func render() string", "[]int{nil}[0]", "type int = *defs.Int", "fmt.Print(len(render())>0)", 0},
		{"conversion", "func render() string", "int(nil)", "type int = *defs.Int", "fmt.Print(len(render())>0)", 0},
		{"len", "func render() string", "len([]int{7})", "func len([]int)*defs.Int{return nil}", "fmt.Print(render()!=\"\")", 0},
		{"cap", "func render() string", "cap([]int{7})", "func cap([]int)*defs.Int{return nil}", "fmt.Print(render()!=\"\")", 0},
		{"new", "func render() string", "*new(int)", "func new(interface{}) **defs.Int {var p *defs.Int; return &p}; var int=7", "fmt.Print(render()!=\"\")", 0},
		{"typed_constant", "const n int = 7; func render() string", "n", "type int = defs.Int", "fmt.Print(render())", 0},
		{"imported_int_result", "func render() string", `strings.Count("aaaa", "a")`, "type int = *defs.Int", "fmt.Print(render())", 1},
		{"literal_despite_alias", "func render() string", "7", "type int = *defs.Int", "fmt.Print(render())", 1},
		{"constant_despite_alias", "const n = 7; func render() string", "n", "type int = *defs.Int", "fmt.Print(render())", 1},
		{"inferred_despite_alias", "var n = 7; func render() string", "n", "type int = *defs.Int", "fmt.Print(render())", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			render := fmt.Sprintf("package main\nimport \"fmt\"\n%s {return fmt.Sprintf(\"%%d\",%s)}\n", tc.decl, tc.expr)
			if tc.name == "imported_int_result" {
				render = strings.Replace(render, `import "fmt"`, "import (\"fmt\"; \"strings\")", 1)
			}
			sibling := fmt.Sprintf("package main\nimport (\"fmt\"; \"witness/defs\")\n%s\nfunc main(){%s}\n", tc.sibling, tc.invoke)
			sources := map[string]string{"render.go": render, "main.go": sibling, "defs/int.go": "package defs; type Int = int\n", "go.mod": "module witness\n\ngo 1.23\n"}
			dir := itoaBoundaryDir(t, tc.name)
			before := itoaModuleRun(t, dir, "before", sources)
			units, gm := itoaParseModule(t, sources)
			for _, cu := range units {
				for _, mark := range cu.Markers.Entries() {
					switch mark.(type) {
					case golang.PartialTypeAttribution, *golang.PartialTypeAttribution:
						t.Fatal("complete original has partial attribution")
					}
				}
			}
			if tc.name == "parameter" {
				probe := visitor.Init(&itoaOperandProbe{})
				probe.Visit(units[0], nil)
				if probe.typ != "int" {
					t.Fatalf("counterexample must carry erased int attribution, got %q", probe.typ)
				}
			}
			ctx := recipe.NewExecutionContext()
			after := itoaRun(t, []java.Tree{units[0], gm}, ctx)[0]
			sources["render.go"] = printer.Print(after)
			out := itoaModuleRun(t, dir, "after", sources)
			if before != out {
				t.Fatalf("output changed: %q -> %q", before, out)
			}
			count := visitor.Init(&itoaAttributedCalls{t: t})
			count.Visit(after, nil)
			if count.count != tc.changes {
				t.Fatalf("got %d conversions, want %d\n%s", count.count, tc.changes, printer.Print(after))
			}
			if tc.changes == 0 {
				store, ok := ctx.GetMessage(recipe.DataTableStoreKey)
				if !ok {
					t.Fatal("held candidate has no audit reason")
				}
				rows := store.(recipe.DataTableStore).GetRows("org.openrewrite.golang.table.ItoaHeldConversions", "")
				if len(rows) != 1 || !strings.Contains(fmt.Sprint(rows[0]), "Value") && !strings.Contains(fmt.Sprint(rows[0]), "file-local") {
					t.Fatalf("missing value/evidence reason: %v", rows)
				}
			}
			if tc.changes == 0 && after != units[0] {
				t.Fatal("held input lost identity")
			}
			if itoaRun(t, []java.Tree{after, gm}, ctx)[0] != after {
				t.Fatal("second cycle changed tree")
			}
			if itoaRun(t, []java.Tree{after, gm}, recipe.NewExecutionContext())[0] != after {
				t.Fatal("fresh cycle changed tree")
			}
		})
	}
}

type itoaOperandProbe struct {
	visitor.GoVisitor
	typ string
}

func (v *itoaOperandProbe) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	if matcher.NewMethodMatcher("fmt Sprintf(..)").Matches(mi) {
		v.typ = matcher.GetFullyQualifiedName(matcher.TypeOfExpression(mi.Arguments.Elements[1].Element))
	}
	return v.GoVisitor.VisitMethodInvocation(mi, p)
}

func itoaParseModule(t *testing.T, sources map[string]string) ([]*golang.CompilationUnit, *golang.GoMod) {
	t.Helper()
	pi := parser.NewProjectImporter("witness", nil)
	for name, src := range sources {
		if strings.HasSuffix(name, ".go") {
			pi.AddSource(name, src)
		}
	}
	p := parser.NewGoParser()
	p.Importer = pi
	units, err := p.ParsePackage([]parser.FileInput{{Path: "render.go", Content: sources["render.go"]}, {Path: "main.go", Content: sources["main.go"]}})
	if err != nil {
		t.Fatal(err)
	}
	gm, err := parser.ParseGoModFile("go.mod", sources["go.mod"])
	if err != nil {
		t.Fatal(err)
	}
	return units, gm
}
func itoaBoundaryDir(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	if root := os.Getenv("ITOA_EVIDENCE_DIR"); root != "" {
		dir = filepath.Join(root, "boundary_"+name)
	}
	return dir
}
func itoaModuleRun(t *testing.T, dir, stage string, sources map[string]string) string {
	t.Helper()
	dir = filepath.Join(dir, stage)
	for name, src := range sources {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("go", "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off")
	out, err := cmd.CombinedOutput()
	if writeErr := os.WriteFile(filepath.Join(dir, "output.txt"), out, 0644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if err != nil {
		t.Fatalf("%s module failed: %v\n%s", stage, err, out)
	}
	return string(out)
}

func TestPreferStrconvItoaStaleSibling(t *testing.T) {
	for _, tc := range []struct{ name, decl, old, new string }{
		{"variable", "func render()string{return fmt.Sprintf(\"%d\",n)}", "var n int=7", "var n *int"},
		{"type", "func render(n I)string{return fmt.Sprintf(\"%d\",n)}", "type I = int", "type I = *int"},
	} {
		for _, reverse := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/reverse=%v", tc.name, reverse), func(t *testing.T) {
				render := "package example\nimport \"fmt\"\n" + tc.decl + "\n"
				units, err := parser.NewGoParser().ParsePackage([]parser.FileInput{{Path: "render.go", Content: render}, {Path: "sibling.go", Content: "package example\n" + tc.old + "\n"}})
				if err != nil {
					t.Fatal(err)
				}
				r := &performance.PreferStrconvItoa{}
				ctx := recipe.NewExecutionContext()
				acc := r.InitialValue(ctx)
				scan := r.Scanner(acc)
				for _, cu := range units {
					scan.Visit(cu, ctx)
				}
				edit := r.EditorWithData(acc)
				changed, err := parser.NewGoParser().Parse("sibling.go", "package example\n"+tc.new+"\n")
				if err != nil {
					t.Fatal(err)
				}
				trees := []java.Tree{units[0], changed}
				if reverse {
					trees[0], trees[1] = trees[1], trees[0]
				}
				results := make([]java.Tree, len(trees))
				for i, tree := range trees {
					after := edit.Visit(tree, ctx)
					results[i] = visitor.DrainAfterVisits(edit, after, ctx)
					if results[i] != tree {
						t.Errorf("stale sibling authorized change:\n%s", printer.Print(results[i]))
					}
				}
				for _, stage := range []struct {
					name  string
					trees []java.Tree
				}{{"before", trees}, {"after", results}} {
					dir := filepath.Join(itoaBoundaryDir(t, fmt.Sprintf("stale_%s_%v", tc.name, reverse)), stage.name)
					if err := os.MkdirAll(dir, 0755); err != nil {
						t.Fatal(err)
					}
					args := []string{"build", "-o", filepath.Join(dir, "package.a")}
					for i, tree := range stage.trees {
						p := filepath.Join(dir, fmt.Sprintf("file%d.go", i))
						if err := os.WriteFile(p, []byte(printer.Print(tree)), 0644); err != nil {
							t.Fatal(err)
						}
						args = append(args, p)
					}
					out, err := exec.Command("go", args...).CombinedOutput()
					if writeErr := os.WriteFile(filepath.Join(dir, "build.log"), out, 0644); writeErr != nil {
						t.Fatal(writeErr)
					}
					if err != nil {
						t.Fatalf("%s failed: %v\n%s", stage.name, err, out)
					}
				}
			})
		}
	}
}

// The shared sweep currently constructs the editor before scanning. Keep an
// actual scanner-before-editor attribution/identity gate for this recipe here.
func TestPreferStrconvItoaScanningAttribution(t *testing.T) {
	for _, expression := range []string{"n", `strings.Count(value(), "a")`} {
		t.Run(expression, func(t *testing.T) {
			source := `package example
import ("fmt"; "strings")
var calls = 0
func value()string{calls++;return "aaaa"}
func render()string{n:=7; _=n; _=strings.Count;return fmt.Sprintf("%d",` + expression + `)}
`
			before, err := parser.NewGoParser().Parse("render.go", source)
			if err != nil {
				t.Fatal(err)
			}
			original := visitor.Init(&itoaCallProbe{})
			original.Visit(before, nil)
			ctx := recipe.NewExecutionContext()
			after := itoaRun(t, []java.Tree{before}, ctx)[0]
			emitted := visitor.Init(&itoaCallProbe{})
			emitted.Visit(after, nil)
			if len(original.sprintf) != 1 || len(emitted.itoa) != 1 {
				t.Fatal("gate did not exercise one conversion")
			}
			fresh, err := parser.NewGoParser().Parse("render.go", printer.Print(after))
			if err != nil {
				t.Fatal(err)
			}
			parsed := visitor.Init(&itoaCallProbe{})
			parsed.Visit(fresh, nil)
			if len(parsed.itoa) != 1 {
				t.Fatal("generated output lacks attributed Itoa")
			}
			got, want := emitted.itoa[0], parsed.itoa[0]
			if itoaCallSignature(got) != itoaCallSignature(want) {
				t.Fatalf("fresh attribution differs: %s != %s", itoaCallSignature(got), itoaCallSignature(want))
			}
			oldArg, newArg := original.sprintf[0].Arguments.Elements[1].Element, got.Arguments.Elements[0].Element
			// Templates refresh node IDs, but retain the bound operand's type and
			// lexical variable binding. Compare source independently of its prefix.
			if strings.TrimSpace(printer.Print(oldArg)) != strings.TrimSpace(printer.Print(newArg)) || matcher.TypeOfExpression(oldArg) != matcher.TypeOfExpression(newArg) {
				t.Fatal("retained operand source/attribution changed")
			}
			if oldID, ok := oldArg.(*java.Identifier); ok {
				newID := newArg.(*java.Identifier)
				if oldID.FieldType != newID.FieldType {
					t.Fatal("retained identifier binding changed")
				}
			}
			for _, nextCtx := range []*recipe.ExecutionContext{ctx, recipe.NewExecutionContext()} {
				if itoaRun(t, []java.Tree{after}, nextCtx)[0] != after {
					t.Fatal("repeat cycle lost identity")
				}
			}
		})
	}
}

type itoaCallProbe struct {
	visitor.GoVisitor
	sprintf, itoa []*java.MethodInvocation
}

func (v *itoaCallProbe) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	if matcher.NewMethodMatcher("fmt Sprintf(..)").Matches(mi) {
		v.sprintf = append(v.sprintf, mi)
	}
	if matcher.NewMethodMatcher("strconv Itoa(..)").Matches(mi) {
		v.itoa = append(v.itoa, mi)
	}
	return v.GoVisitor.VisitMethodInvocation(mi, p)
}
func itoaCallSignature(mi *java.MethodInvocation) string {
	mt := mi.MethodType
	parts := []string{matcher.GetFullyQualifiedName(mt.DeclaringType), mt.Name, matcher.GetFullyQualifiedName(mt.ReturnType), matcher.GetFullyQualifiedName(matcher.TypeOfExpression(mi.Select.Element))}
	for _, typ := range mt.ParameterTypes {
		parts = append(parts, matcher.GetFullyQualifiedName(typ))
	}
	return strings.Join(parts, "|")
}
