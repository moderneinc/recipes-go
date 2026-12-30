/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

func TestSweepEditorUsesCompletedScan(t *testing.T) {
	for _, queued := range []bool{false, true} {
		t.Run(map[bool]string{false: "scanner", true: "scannerAfterVisit"}[queued], func(t *testing.T) {
			cu, err := parser.NewGoParser().Parse("main.go", "package main\nvar before = 1\n")
			if err != nil {
				t.Fatal(err)
			}
			out, err := runSweepPass(&sweepScanRecipe{queued: queued}, cu)
			if err != nil {
				t.Fatal(err)
			}
			if got := printer.Print(out); got != "package main\nvar after = 1\n" {
				t.Fatalf("editor did not use the completed scan: %s", got)
			}
		})
	}
}

func TestRepositorySweepUsesCompletedScan(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "main.go")
	if err := os.WriteFile(file, []byte("package main\nvar before = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	result := sweepFile(parser.NewGoParser(), []recipe.Recipe{&sweepScanRecipe{}}, root, file)
	if result.parseFail != "" || len(result.problems) != 0 || result.findings["Scan before editing"] != 1 {
		t.Fatalf("scanning rewrite was not verified: %+v", result)
	}
}

type sweepScanRecipe struct {
	recipe.ScanningBase
	queued bool
}

func (*sweepScanRecipe) Name() string                              { return "test.SweepScan" }
func (*sweepScanRecipe) DisplayName() string                       { return "Scan before editing" }
func (*sweepScanRecipe) Description() string                       { return "Use evidence completed by the scanner." }
func (*sweepScanRecipe) InitialValue(*recipe.ExecutionContext) any { return new(bool) }
func (r *sweepScanRecipe) Scanner(acc any) recipe.TreeVisitor {
	v := visitor.Init(&sweepScanVisitor{found: acc.(*bool)})
	if !r.queued {
		return v
	}
	return visitor.Init(&sweepQueuedScan{next: v})
}
func (*sweepScanRecipe) EditorWithData(acc any) recipe.TreeVisitor {
	if !*acc.(*bool) {
		return nil
	}
	return visitor.Init(&sweepRenameVisitor{})
}

type sweepScanVisitor struct {
	visitor.GoVisitor
	found *bool
}

func (v *sweepScanVisitor) VisitIdentifier(id *java.Identifier, p any) java.J {
	if id.Name == "before" {
		*v.found = true
	}
	return id
}

type sweepQueuedScan struct {
	visitor.GoVisitor
	next recipe.TreeVisitor
}

func (v *sweepQueuedScan) VisitIdentifier(id *java.Identifier, p any) java.J {
	v.DoAfterVisit(v.next)
	return id
}

type sweepRenameVisitor struct{ visitor.GoVisitor }

func (*sweepRenameVisitor) VisitIdentifier(id *java.Identifier, p any) java.J {
	if id.Name == "before" {
		return id.WithName("after")
	}
	return id
}

func TestSweepReportsVisitorFactoryPanics(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "main.go")
	if err := os.WriteFile(file, []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, phase := range []string{"initial", "scanner", "editor"} {
		t.Run(phase, func(t *testing.T) {
			r := &sweepFactoryPanic{phase: phase}
			cu, err := parser.NewGoParser().Parse("main.go", "package main\n")
			if err != nil {
				t.Fatal(err)
			}
			if _, err = runSweepPass(r, cu); err == nil || !strings.Contains(err.Error(), phase) {
				t.Fatalf("missing %s panic: %v", phase, err)
			}
			result := sweepFile(parser.NewGoParser(), []recipe.Recipe{r}, root, file)
			if len(result.problems) != 1 || !strings.Contains(result.problems[0], phase) {
				t.Fatalf("missing %s finding: %+v", phase, result)
			}
		})
	}
}

type sweepFactoryPanic struct {
	recipe.ScanningBase
	phase string
}

func (*sweepFactoryPanic) Name() string        { return "test.FactoryPanic" }
func (*sweepFactoryPanic) DisplayName() string { return "Factory panic" }
func (*sweepFactoryPanic) Description() string { return "Exercise panic reporting in sweep phases." }
func (r *sweepFactoryPanic) InitialValue(*recipe.ExecutionContext) any {
	if r.phase == "initial" {
		panic(r.phase)
	}
	return nil
}
func (r *sweepFactoryPanic) Scanner(any) recipe.TreeVisitor {
	if r.phase == "scanner" {
		panic(r.phase)
	}
	return nil
}
func (r *sweepFactoryPanic) EditorWithData(any) recipe.TreeVisitor { panic(r.phase) }
