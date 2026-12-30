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

type itoaWitness struct {
	name, declarations, setup, expression string
	changes                               int
}

func TestPreferStrconvItoaNativeWitnesses(t *testing.T) {
	cases := []itoaWitness{
		{"int_parameter", `func render(n int) string { return fmt.Sprintf("%d", n) }`, "", "render(7)", 0},
		{"constant_chain", "const first = 2; const second = first+3", "n := second", `fmt.Sprintf("%d", n)`, 1},
		{"var_chain", "var first = 2", "second := first+3; n:=second", `fmt.Sprintf("%d", n)`, 1},
		{"unary", "", "n := 7", `fmt.Sprintf("%d", ^(-n))`, 1},
		{"multi_initializer", "", "n, m := 7, 8; _ = m", `fmt.Sprintf("%d", n)`, 1},
		{"inferred_rune", "", "n := 'A'", `fmt.Sprintf("%d", n)`, 0},
		{"typed_int_constant", "const n int = 7", "", `fmt.Sprintf("%d", n)`, 0},
		{"explicit_int_var", "var n int = 7", "", `fmt.Sprintf("%d", n)`, 0},
		{"iota", "const n = iota", "", `fmt.Sprintf("%d", n)`, 0},
		{"implicit_constant", "const (m = 7; n)", "", `fmt.Sprintf("%d", n)`, 0},
		{"local_object_shadow", "var n = 7", "n := new(int)", `fmt.Sprintf("%d", n)`, 0},
		{"int_local", "", "n := 7", `fmt.Sprintf("%d", n)`, 1},
		{"integer", "", "", `fmt.Sprintf("%d", 7)`, 1},
		{"rune", "", "", `fmt.Sprintf("%d", 'A')`, 1},
		{"binary_constant", "", "", `fmt.Sprintf("%d", 2+3)`, 1},
		{"int_constant", "const n = 2+3", "", `fmt.Sprintf("%d", n)`, 1},
		{"rune_constant", "const n = 'A'+1", "", `fmt.Sprintf("%d", n)`, 1},
		{"alias_int", "type I = int", "var n I = 7", `fmt.Sprintf("%d", n)`, 0},
		{"int_return_once", "var calls int; func value() int { calls++; return 7 }", "", `fmt.Sprintf("%d", value()) + fmt.Sprintf("%d",calls)`, 0},
		{"int_field", "type S struct { N int }", "n := S{7}", `fmt.Sprintf("%d", n.N)`, 0},
		{"int_method", "type S struct{}; func (S) N() int { return 7 }", "n := S{}", `fmt.Sprintf("%d", n.N())`, 0},
		{"int_slice_index", "", "n := []int{7}", `fmt.Sprintf("%d", n[0])`, 0},
		{"int_pointer_deref", "", "n := 7", `fmt.Sprintf("%d", *(&n))`, 0},
		{"builtin_len", "", "n := []int{7}", `fmt.Sprintf("%d", len(n))`, 0},
		{"builtin_cap", "", "n := make([]int, 1, 4)", `fmt.Sprintf("%d", cap(n))`, 0},
		{"reassignment", "", "n := 7; n = 8", `fmt.Sprintf("%d", n)`, 1},
		{"closure_shadow", `func render(n *int) string { f := func(n int) string { return fmt.Sprintf("%d", n) }; return f(7) }`, "", "render(nil)", 0},
		{"inner_comment", "", "n := 7", `fmt.Sprintf("%d", (n /* value */ + 1))`, 1},
		{"float_literal", "", "", `fmt.Sprintf("%d", 7.0)`, 0},
		{"float_constant", "const n = 2.0+3.0", "", `fmt.Sprintf("%d", n)`, 0},
		{"complex_constant", "const n = 7+0i", "", `fmt.Sprintf("%d", n)`, 0},
		{"typed_rune", "const n rune = 'A'", "", `fmt.Sprintf("%d", n)`, 0},
		{"pointer", "", "n := new(int)", `fmt.Sprintf("%d", n)`, 0},
		{"pointer_return", "func value() *int { return new(int) }", "", `fmt.Sprintf("%d", value())`, 0},
		{"pointer_field", "type S struct { N *int }", "n := S{}", `fmt.Sprintf("%d", n.N)`, 0},
		{"pointer_method", "type S struct{}; func (S) N() *int { return nil }", "n := S{}", `fmt.Sprintf("%d", n.N())`, 0},
		{"pointer_alias", "type I = *int", "var n I", `fmt.Sprintf("%d", n)`, 0},
		{"shadowed_int", "type builtinInt = int", "type int = *builtinInt; var n int", `fmt.Sprintf("%d", n)`, 0},
		{"named_int", "type N int", "var n N = 7", `fmt.Sprintf("%d", n)`, 0},
		{"formatter", `type N int; func (N) Format(s fmt.State, v rune) { fmt.Fprint(s, "custom") }`, "var n N = 7", `fmt.Sprintf("%d", n)`, 0},
		{"generic", `func render[T ~int](n T) string { return fmt.Sprintf("%d", n) }`, "", "render(7)", 0},
		{"interface", "", "var n any = 7", `fmt.Sprintf("%d", n)`, 0},
		{"slice", "", "n := []int{7}", `fmt.Sprintf("%d", n)`, 0},
		{"ellipsis", "", "n := []any{7}", `fmt.Sprintf("%d", n...)`, 0},
		{"two_values", "", "", `fmt.Sprintf("%d", 7, 8)`, 0},
		{"other_format", "", "", `fmt.Sprintf("%04d", 7)`, 0},
		{"shadowed_strconv", "", "strconv := 1; _ = strconv", `fmt.Sprintf("%d", 7)`, 1},
		{"shadowed_len", "", "len := func([]int) *int { return nil }", `fmt.Sprintf("%d", len(nil))`, 0},
		{"comment_on_format", "", "", `fmt.Sprintf(/* format */ "%d", 7)`, 0},
	}
	for _, typ := range []string{"int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64", "uintptr", "float32", "float64"} {
		cases = append(cases, itoaWitness{typ, "", "var n " + typ + " = 7", `fmt.Sprintf("%d", n)`, 0})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := fmt.Sprintf("package main\nimport \"fmt\"\n%s\nfunc main() { %s; print(%s) }\n", tc.declarations, tc.setup, tc.expression)
			cu, err := parser.NewGoParser().Parse("main.go", before)
			if err != nil {
				t.Fatal(err)
			}
			if printer.Print(cu) != before {
				t.Fatal("baseline did not roundtrip")
			}
			ctx := recipe.NewExecutionContext()
			afterTree := itoaRun(t, []java.Tree{cu}, ctx)[0]
			after := printer.Print(afterTree)
			if (after != before) != (tc.changes > 0) {
				t.Fatalf("expected %d conversions; output:\n%s", tc.changes, after)
			}
			counter := visitor.Init(&itoaAttributedCalls{t: t})
			counter.Visit(afterTree, nil)
			if counter.count != tc.changes {
				t.Fatalf("Itoa calls=%d, want %d", counter.count, tc.changes)
			}
			second := itoaRun(t, []java.Tree{afterTree}, ctx)[0]
			if second != afterTree || printer.Print(second) != after {
				t.Fatal("second cycle did not preserve tree identity")
			}
			if tc.changes == 0 && afterTree != cu {
				t.Fatal("held input lost tree identity")
			}
			parsed, err := parser.NewGoParser().Parse("main.go", after)
			if err != nil || printer.Print(parsed) != after {
				t.Fatalf("generated output did not roundtrip: %v", err)
			}
			dir := t.TempDir()
			if root := os.Getenv("ITOA_EVIDENCE_DIR"); root != "" {
				dir = filepath.Join(root, tc.name)
				if err := os.MkdirAll(dir, 0755); err != nil {
					t.Fatal(err)
				}
			}
			beforeOut := itoaBuildRun(t, dir, "before", before)
			afterOut := itoaBuildRun(t, dir, "after", after)
			if tc.changes > 0 && beforeOut != afterOut {
				t.Fatalf("output changed: %q -> %q", beforeOut, afterOut)
			}
			if tc.changes > 0 && strings.Count(before, "/* value */") != strings.Count(after, "/* value */") {
				t.Fatal("comment duplicated or lost")
			}
		})
	}
}

func itoaBuildRun(t *testing.T, dir, stage, source string) string {
	t.Helper()
	file := filepath.Join(dir, stage+".go")
	if err := os.WriteFile(file, []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, stage)
	cmd := exec.Command("go", "build", "-o", binary, file)
	cmd.Env = append(os.Environ(), "GOWORK=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s does not build: %v\n%s\n%s", stage, err, out, source)
	}
	out, err := exec.Command(binary).CombinedOutput()
	if err != nil {
		t.Fatalf("%s does not run: %v\n%s", stage, err, out)
	}
	if err := os.WriteFile(filepath.Join(dir, stage+".out"), out, 0644); err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func itoaRun(t *testing.T, trees []java.Tree, ctx *recipe.ExecutionContext) []java.Tree {
	t.Helper()
	r := &performance.PreferStrconvItoa{}
	acc := r.InitialValue(ctx)
	scan := r.Scanner(acc)
	for _, tree := range trees {
		scan.Visit(tree, ctx)
	}
	editor := r.EditorWithData(acc)
	result := make([]java.Tree, len(trees))
	for i, tree := range trees {
		result[i] = editor.Visit(tree, ctx)
		result[i] = visitor.DrainAfterVisits(editor, result[i], ctx)
	}
	return result
}

type itoaAttributedCalls struct {
	visitor.GoVisitor
	t     *testing.T
	count int
}

func (v *itoaAttributedCalls) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	if matcher.NewMethodMatcher("strconv Itoa(..)").Matches(mi) {
		if len(mi.MethodType.ParameterTypes) != 1 || matcher.GetFullyQualifiedName(mi.MethodType.ParameterTypes[0]) != "int" {
			v.t.Errorf("Itoa has incorrect parameter attribution: %#v", mi.MethodType)
		}
		v.count++
		if matcher.GetFullyQualifiedName(mi.MethodType.ReturnType) != "string" {
			v.t.Error("Itoa lacks string return attribution")
		}
		if mi.Select != nil && matcher.GetFullyQualifiedName(matcher.TypeOfExpression(mi.Select.Element)) != "strconv" {
			v.t.Error("Itoa qualifier lacks strconv attribution")
		}
	}
	return v.GoVisitor.VisitMethodInvocation(mi, p)
}

func TestPreferStrconvItoaBindingsAndPackages(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		changes      int
	}{
		{"same_line_import", `package main; import "fmt"; func main(){print(fmt.Sprintf("%d",7))}`, 0},
		{"retained_fmt_import", `package main
import "fmt"
func main(){fmt.Print(fmt.Sprintf("%d",7))}
`, 0},
		{"fmt_alias", `package main
import f "fmt"
func main(){ print(f.Sprintf("%d",7)) }
`, 1},
		{"strconv_alias", `package main
import ("fmt"; s "strconv")
func main(){ fmt.Print(s.Itoa(1), fmt.Sprintf("%d",7)) }
`, 2},
		{"shadowed_alias", `package main
import ("fmt"; s "strconv")
var _ = s.Itoa
func main(){ s := 1; _ = s; fmt.Print(fmt.Sprintf("%d",7)) }
`, 0},
		{"fake_fmt", `package main
import "fmt"
type F struct{}
func (F) Sprintf(_ string,n int) string { return "custom" }
func render() string { fmt:=F{}; return fmt.Sprintf("%d",7) }
func main(){fmt.Print(render())}
`, 0},
		{"dot_strconv", `package main
import ("fmt"; . "strconv")
func main(){fmt.Print(Itoa(1),fmt.Sprintf("%d",7))}
`, 1},
		{"leading_comments", `package main
import "fmt"
func render() string {
 n := 7
 // leading
 return /* call */ fmt.Sprintf("%d", (n /* inside */ + 1))
}
func main(){print(render())}
`, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cu, err := parser.NewGoParser().Parse("main.go", tc.source)
			if err != nil {
				t.Fatal(err)
			}
			result := itoaRun(t, []java.Tree{cu}, recipe.NewExecutionContext())[0]
			counter := visitor.Init(&itoaAttributedCalls{t: t})
			counter.Visit(result, nil)
			if counter.count != tc.changes {
				t.Fatalf("got %d Itoa calls want %d\n%s", counter.count, tc.changes, printer.Print(result))
			}
			dir := t.TempDir()
			if root := os.Getenv("ITOA_EVIDENCE_DIR"); root != "" {
				dir = filepath.Join(root, "binding_"+tc.name)
				if err := os.MkdirAll(dir, 0755); err != nil {
					t.Fatal(err)
				}
			}
			before := itoaBuildRun(t, dir, "before", tc.source)
			after := itoaBuildRun(t, dir, "after", printer.Print(result))
			if before != after {
				t.Fatalf("outputs differ: %q %q", before, after)
			}
			if tc.name == "leading_comments" {
				for _, c := range []string{"// leading", "/* call */", "/* inside */"} {
					if strings.Count(printer.Print(result), c) != 1 {
						t.Errorf("comment not preserved once: %s", c)
					}
				}
			}
		})
	}
	for _, sibling := range []string{
		"var strconv = 1",
		"type I = *int; var n I",
		"type int = *int64; var n int",
		"func value() *int { return nil }; var n = value()",
	} {
		t.Run(sibling, func(t *testing.T) {
			expression := "n"
			if strings.HasPrefix(sibling, "var strconv") {
				expression = "7"
			}
			inputs := []parser.FileInput{{Path: "pkg/a.go", Content: fmt.Sprintf("package example\nimport \"fmt\"\nfunc f()string{return fmt.Sprintf(\"%%d\",%s)}\n", expression)}, {Path: "pkg/b.go", Content: "package example\n" + sibling + "\n"}}
			for _, reverse := range []bool{false, true} {
				units, err := parser.NewGoParser().ParsePackage(inputs)
				if err != nil {
					t.Fatal(err)
				}
				trees := []java.Tree{units[0], units[1]}
				if reverse {
					trees[0], trees[1] = trees[1], trees[0]
				}
				result := itoaRun(t, trees, recipe.NewExecutionContext())
				for _, stage := range []struct {
					name  string
					trees []java.Tree
				}{{"before", trees}, {"after", result}} {
					dir := t.TempDir()
					args := []string{"build", "-o", filepath.Join(dir, "package.a")}
					for i, tree := range stage.trees {
						name := filepath.Join(dir, fmt.Sprintf("file%d.go", i))
						if err := os.WriteFile(name, []byte(printer.Print(tree)), 0644); err != nil {
							t.Fatal(err)
						}
						args = append(args, name)
					}
					cmd := exec.Command("go", args...)
					cmd.Env = append(os.Environ(), "GOWORK=off")
					if out, err := cmd.CombinedOutput(); err != nil {
						t.Fatalf("%s package does not compile: %v\n%s", stage.name, err, out)
					}
				}
				for i := range trees {
					if !strings.HasPrefix(sibling, "var strconv") && result[i] != trees[i] {
						t.Fatalf("unsafe sibling input changed in reverse=%v", reverse)
					}
				}
			}
		})
	}
}

func TestPreferStrconvItoaIncompleteAndAudit(t *testing.T) {
	source := `package example
import "fmt"
func f(n *int) string { return fmt.Sprintf("%d",n)+fmt.Sprintf("%d",n)+fmt.Sprintf("%04d",7) }
`
	cu, err := parser.NewGoParser().Parse("pkg/main.go", source)
	if err != nil {
		t.Fatal(err)
	}
	ctx := recipe.NewExecutionContext()
	result := itoaRun(t, []java.Tree{cu}, ctx)[0]
	itoaRun(t, []java.Tree{result}, ctx)
	store, ok := ctx.GetMessage(recipe.DataTableStoreKey)
	if !ok {
		t.Fatal("no held audit")
	}
	rows := store.(recipe.DataTableStore).GetRows("org.openrewrite.golang.table.ItoaHeldConversions", "")
	if len(rows) != 2 {
		t.Fatalf("got %d held rows, want two distinct candidates once each", len(rows))
	}
	for _, input := range []struct{ path, src string }{
		{"", `package example; import "fmt"; func f(n int)string{return fmt.Sprintf("%d",n)}`},
		{"pkg/main.go", `package example; import "fmt"; func f()string{return fmt.Sprintf("%d",missing)}`},
		{"pkg/main.go", `package example; import ("fmt"; "unknown.invalid/library"); var _ = library.X; func f(n int)string{return fmt.Sprintf("%d",n)}`},
	} {
		unit, err := parser.NewGoParser().Parse(input.path, input.src)
		if err != nil {
			t.Fatal(err)
		}
		if after := itoaRun(t, []java.Tree{unit}, recipe.NewExecutionContext())[0]; after != unit {
			t.Fatalf("incomplete input changed: %s", input.src)
		}
	}
}

func TestPreferStrconvItoaPartialAndSuccessfulAudit(t *testing.T) {
	source := "package example\nimport \"fmt\"\nfunc f()string{n:=7;return fmt.Sprintf(\"%d\",n)}\n"
	unit, err := parser.NewGoParser().Parse("main.go", source)
	if err != nil {
		t.Fatal(err)
	}
	partial := unit.WithMarkers(java.AddMarker(unit.Markers, golang.NewPartialTypeAttribution("missing sibling")))
	if after := itoaRun(t, []java.Tree{partial}, recipe.NewExecutionContext())[0]; after != partial {
		t.Fatal("partial attribution permitted a proof")
	}
	ctx := recipe.NewExecutionContext()
	if after := itoaRun(t, []java.Tree{unit}, ctx)[0]; after == unit {
		t.Fatal("file-local inferred int value did not convert")
	}
	if store, exists := ctx.GetMessage(recipe.DataTableStoreKey); exists {
		if rows := store.(recipe.DataTableStore).GetRows("org.openrewrite.golang.table.ItoaHeldConversions", ""); len(rows) != 0 {
			t.Fatal("success emitted held row")
		}
	}
}
