/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package errorhandling_test

import (
	"encoding/json"
	"go/importer"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/moderneinc/recipes-go/recipes/errorhandling"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// Exercise the real scanning lifecycle, including go.mod, sibling files and
// deferred import visitors. Comparing printed strings alone misses binding bugs.
func errorsAsApply(t *testing.T, trees []java.Tree, ctx *recipe.ExecutionContext) []java.Tree {
	t.Helper()
	var r recipe.Recipe = &errorhandling.UseErrorsAs{}
	var v recipe.TreeVisitor
	if s, ok := r.(recipe.ScanningRecipe); ok {
		acc := s.InitialValue(ctx)
		scan := s.Scanner(acc)
		for _, tree := range trees {
			if scan.Visit(tree, ctx) != tree {
				t.Fatal("scanner changed source")
			}
		}
		v = s.EditorWithData(acc)
	} else {
		v = r.Editor()
	}
	result := make([]java.Tree, len(trees))
	for i, tree := range trees {
		n := v.Visit(tree, ctx)
		if n == nil {
			n = tree
		}
		result[i] = visitor.DrainAfterVisits(v, n, ctx)
	}
	return result
}

func errorsAsParse(t *testing.T, sources map[string]string, parseOnly bool) ([]java.Tree, []string) {
	t.Helper()
	imp := parser.NewProjectImporter("witness", importer.Default())
	var paths []string
	for p, s := range sources {
		paths = append(paths, p)
		if strings.HasSuffix(p, ".go") {
			imp.AddSource(p, s)
		}
	}
	sort.Strings(paths)
	gp := parser.NewGoParser()
	gp.Importer = imp
	gp.ParseOnly = parseOnly
	groups := map[string][]parser.FileInput{}
	var trees []java.Tree
	var ordered []string
	for _, p := range paths {
		if strings.HasSuffix(p, ".go") {
			key := filepath.Dir(p) + ":" + parser.PackageNameOf(p, sources[p])
			groups[key] = append(groups[key], parser.FileInput{Path: p, Content: sources[p]})
		} else if filepath.Base(p) == "go.mod" {
			gm, e := parser.ParseGoModFile(p, sources[p])
			if e != nil {
				trees = append(trees, java.NewParseError(p, sources[p], e))
			} else {
				trees = append(trees, gm)
			}
			ordered = append(ordered, p)
		}
	}
	var keys []string
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		files := groups[k]
		cus, e := gp.ParsePackage(files)
		if e != nil {
			t.Fatal(e)
		}
		for i, cu := range cus {
			if printer.Print(cu) != sources[files[i].Path] {
				t.Fatalf("roundtrip %s", files[i].Path)
			}
			trees = append(trees, cu)
			ordered = append(ordered, files[i].Path)
		}
	}
	return trees, ordered
}

func errorsAsRun(t *testing.T, sources map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for p, s := range sources {
		dest := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dest, []byte(s), 0644); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"run", "."}
	if _, ok := sources["go.mod"]; !ok {
		args = []string{"run", "main.go"}
	}
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0")
	b, e := cmd.CombinedOutput()
	if e != nil {
		t.Fatalf("native %v: %v\n%s\n%s", args, e, b, sources["main.go"])
	}
	return string(b)
}

func TestUseErrorsAsNativeWitnesses(t *testing.T) {
	b, e := os.ReadFile("testdata/errors_as_witnesses.json")
	if e != nil {
		t.Fatal(e)
	}
	var cases map[string]map[string]string
	if e = json.Unmarshal(b, &cases); e != nil {
		t.Fatal(e)
	}
	// Wrapper/custom-As differences are the deliberate purpose of this recipe.
	intended := map[string]string{"wrapped": "7\n", "custom_as": "custom As\n9\n"}
	holds := map[string]bool{}
	for _, s := range strings.Fields("blank comments shadow_operand shadow_global_operand alias_errors blank_import dot_errors import_collision local_errors shadowed_as sibling_errors old_module unknown_module generic_invalid generic_error label else_if alternate_bool negated any_operand call_operand field_operand") {
		holds[s] = true
	}
	var names []string
	for n := range cases {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			sources := cases[name]
			before := errorsAsRun(t, sources)
			trees, paths := errorsAsParse(t, sources, false)
			ctx := recipe.NewExecutionContext()
			after := errorsAsApply(t, trees, ctx)
			second := errorsAsApply(t, after, ctx)
			output := map[string]string{}
			for p, s := range sources {
				output[p] = s
			}
			changed := false
			for i, n := range after {
				s := printer.Print(n)
				output[paths[i]] = s
				if strings.HasSuffix(paths[i], ".go") && s != sources[paths[i]] {
					changed = true
				}
				if second[i] != n || printer.Print(second[i]) != s {
					t.Errorf("second cycle changed %s", paths[i])
				}
				if s == sources[paths[i]] && n != trees[i] {
					t.Errorf("unchanged tree replaced %s", paths[i])
				}
			}
			if changed == holds[name] {
				t.Errorf("changed=%v, want %v", changed, !holds[name])
			}
			rows := errorsAsRows(ctx)
			wantRows := 0
			if (holds[name] && name != "any_operand") || name == "else_if_outer" || name == "nested_old_module" {
				wantRows = 1
			}
			if len(rows) != wantRows {
				t.Fatalf("held rows %v, want %d (including second cycle)", rows, wantRows)
			}
			for _, row := range rows {
				if row.Assertion == "" || row.Reason == "" || row.SourcePath == "" {
					t.Fatalf("incomplete held row: %+v", row)
				}
			}
			got := errorsAsRun(t, output)
			want := before
			if s, ok := intended[name]; ok {
				want = s
			}
			if got != want {
				t.Errorf("stdout %q, want %q", got, want)
			}
		})
	}
}
