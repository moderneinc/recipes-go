/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package expstd_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/moderneinc/recipes-go/recipes/migration/expstd"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
	"github.com/stretchr/testify/require"
)

type expFile struct{ path, source string }

func expRewrite(t *testing.T, r recipe.ScanningRecipe, files ...expFile) map[string]string {
	t.Helper()
	return expRewriteContext(t, r, recipe.NewExecutionContext(), files...)
}

func expRewriteContext(t *testing.T, r recipe.ScanningRecipe, ctx *recipe.ExecutionContext, files ...expFile) map[string]string {
	t.Helper()
	acc := r.InitialValue(ctx)
	scanner := r.Scanner(acc)
	trees := make([]java.Tree, len(files))
	for i, file := range files {
		var err error
		if strings.HasSuffix(file.path, "go.mod") {
			trees[i], err = parser.ParseGoModFile(file.path, file.source)
		} else {
			trees[i], err = parser.NewGoParser().Parse(file.path, file.source)
		}
		require.NoError(t, err)
		require.Equal(t, file.source, printer.Print(trees[i]))
		scanner.Visit(trees[i], ctx)
	}
	out := map[string]string{}
	for i, tree := range trees {
		v := r.EditorWithData(acc)
		out[files[i].path] = printer.Print(visitor.DrainAfterVisits(v, v.Visit(tree, ctx), ctx))
	}
	return out
}
func expMod(version string) string {
	goDirective := ""
	if version != "" {
		goDirective = "go " + version + "\n\n"
	}
	return "module example.com/app\n\n" + goDirective + "require golang.org/x/exp v0.0.0-20240103183307-be819d1f06fc\n"
}

func TestExpStdUsesEachFilesModuleVersion(t *testing.T) {
	for _, c := range []struct {
		name, source string
		minimum      int
		newRecipe    func() recipe.ScanningRecipe
	}{
		{"slices", `package p;import "golang.org/x/exp/slices";func f(s []int)bool{return slices.Contains(s,1)}`, 21, func() recipe.ScanningRecipe { return &expstd.MigrateXExpSlicesToStdlib{} }},
		{"maps", `package p;import "golang.org/x/exp/maps";func f(m map[string]int)map[string]int{return maps.Clone(m)}`, 21, func() recipe.ScanningRecipe { return &expstd.MigrateXExpMapsToStdlib{} }},
		{"map iterators", `package p;import "golang.org/x/exp/maps";func f(m map[string]int)[]string{return maps.Keys(m)}`, 23, func() recipe.ScanningRecipe { return &expstd.MigrateXExpMapsToStdlib{} }},
		{"constraints", `package p;import "golang.org/x/exp/constraints";func f[T constraints.Ordered](x T)T{return x}`, 21, func() recipe.ScanningRecipe { return &expstd.MigrateXExpConstraintsToStdlib{} }},
		{"slog", `package p;import "golang.org/x/exp/slog";func f(){slog.Info("hello")}`, 21, func() recipe.ScanningRecipe { return &expstd.MigrateXExpSlogToStdlib{} }},
	} {
		for _, reverse := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/reverse=%t", c.name, reverse), func(t *testing.T) {
				modules := []expFile{{"legacy/go.mod", expMod(fmt.Sprintf("1.%d", c.minimum-1))}, {"modern/go.mod", expMod(fmt.Sprintf("1.%d", c.minimum))}}
				if reverse {
					modules[0], modules[1] = modules[1], modules[0]
				}
				files := append(modules, expFile{"legacy/main.go", c.source}, expFile{"modern/main.go", c.source})
				out := expRewrite(t, c.newRecipe(), files...)
				require.Equal(t, c.source, out["legacy/main.go"])
				require.NotEqual(t, c.source, out["modern/main.go"])
			})
		}
		t.Run(c.name+"/unknown", func(t *testing.T) {
			out := expRewrite(t, c.newRecipe(), expFile{"main.go", c.source})
			require.Equal(t, c.source, out["main.go"])
		})
	}
}
func TestExpStdNestedModuleBoundaries(t *testing.T) {
	source := `package p;import "golang.org/x/exp/slices";func f(s []int)bool{return slices.Contains(s,1)}`
	for _, version := range []string{"1.20", "", "2.0"} {
		t.Run(version, func(t *testing.T) {
			out := expRewrite(t, &expstd.MigrateXExpSlicesToStdlib{}, expFile{"./go.mod", expMod("1.23")}, expFile{"./legacy/go.mod", expMod(version)}, expFile{"./legacy/main.go", source}, expFile{"./legacy2/main.go", source})
			require.Equal(t, source, out["./legacy/main.go"])
			require.NotEqual(t, source, out["./legacy2/main.go"])
		})
	}
}
func TestExpStandaloneCleanupKeepsImportedDependency(t *testing.T) {
	source := `package p;import "golang.org/x/exp/slices";func f(s []int)bool{return slices.Contains(s,1)}`
	out := expRewrite(t, &expstd.RemoveXExpDependency{}, expFile{"go.mod", expMod("1.23")}, expFile{"main.go", source})
	require.Equal(t, expMod("1.23"), out["go.mod"])
	require.Equal(t, source, out["main.go"])
}
func TestExpUnresolvedModuleRequirementsArePreserved(t *testing.T) {
	imported := `package p;import "golang.org/x/exp/rand";func f()uint64{return rand.Uint64()}`
	out := expRewrite(t, &expstd.RemoveXExpDependency{}, expFile{"go.mod", expMod("1.23")}, expFile{"main.go", "package p"}, expFile{"nested/go.mod", expMod("1.23")}, expFile{"nested/main.go", imported})
	require.Contains(t, out["go.mod"], "require golang.org/x/exp")
	require.Equal(t, expMod("1.23"), out["nested/go.mod"])
}
func TestExpCleanupNeedsOwnedSourceEvidence(t *testing.T) {
	for _, r := range []recipe.ScanningRecipe{&expstd.RemoveXExpDependency{}, &expstd.MigrateXExpToStdlib{}} {
		out := expRewrite(t, r, expFile{"go.mod", expMod("1.23")}, expFile{"nested/go.mod", expMod("1.23")}, expFile{"nested/main.go", "package p"})
		require.Equal(t, expMod("1.23"), out["go.mod"])
		require.Contains(t, out["nested/go.mod"], "require golang.org/x/exp")
	}
}
func TestExpCompositeRespectsNestedModules(t *testing.T) {
	source := `package p;import "golang.org/x/exp/slices";func f(s []int)bool{return slices.Contains(s,1)}`
	out := expRewrite(t, &expstd.MigrateXExpToStdlib{}, expFile{"go.mod", expMod("1.23")}, expFile{"main.go", source}, expFile{"nested/go.mod", expMod("1.20")}, expFile{"nested/main.go", source})
	require.NotContains(t, out["main.go"], "golang.org/x/exp")
	require.Contains(t, out["go.mod"], "require golang.org/x/exp")
	require.Equal(t, source, out["nested/main.go"])
	require.Equal(t, expMod("1.20"), out["nested/go.mod"])
}

func TestExpMapsRangeRespectsFileLanguageVersion(t *testing.T) {
	for _, tag := range []string{" go1.21", " go1.22", " go1.23", "\tgo1.21"} {
		t.Run(tag, func(t *testing.T) {
			source := "//go:build" + tag + "\n\npackage p\nimport \"golang.org/x/exp/maps\"\nfunc f(m map[string]int){for _,k:=range maps.Keys(m){_ = k}}\n"
			out := expRewrite(t, &expstd.MigrateXExpMapsToStdlib{}, expFile{"go.mod", expMod("1.23")}, expFile{"main.go", source})
			if strings.TrimSpace(tag) == "go1.23" {
				require.Contains(t, out["main.go"], "range maps.Keys(m)")
			} else {
				require.Contains(t, out["main.go"], "range slices.Collect(maps.Keys(m))")
			}
		})
	}
}

func TestExpModuleAuditMatchesDependencyDecisions(t *testing.T) {
	source := `package p
import "golang.org/x/exp/slices"
func f(s []int)bool{return slices.Contains(s,1)}
`
	files := []expFile{
		{"modern/main.go", source},
		{"legacy/main.go", source},
		{"unused/main.go", "package p"},
		{"modern/go.mod", expMod("1.23")},
		{"legacy/go.mod", expMod("1.20")},
		{"unused/go.mod", expMod("1.23")},
		{"unloaded/go.mod", expMod("1.23")},
	}
	ctx := recipe.NewExecutionContext()
	store := recipe.NewInMemoryDataTableStore()
	ctx.PutMessage(recipe.DataTableStoreKey, store)
	audit := expRewriteContext(t, &expstd.AuditXExpModules{}, ctx, files...)
	for _, f := range files {
		require.Equal(t, f.source, audit[f.path])
	}
	rows := store.GetRows(expstd.XExpModuleTable.Descriptor().Name, "")
	require.Len(t, rows, 4)
	standalone := expRewrite(t, &expstd.RemoveXExpDependency{}, files...)
	composite := expRewrite(t, &expstd.MigrateXExpToStdlib{}, files...)
	for _, value := range rows {
		row := value.(expstd.XExpModuleRow)
		require.Equal(t, !strings.Contains(standalone[row.SourcePath], "require golang.org/x/exp"), row.RemoveNow)
		require.Equal(t, !strings.Contains(composite[row.SourcePath], "require golang.org/x/exp"), row.RemoveAfterMigration)
		if row.SourcePath == "modern/go.mod" {
			require.Equal(t, 1, row.ParsedSources)
			require.Equal(t, 1, row.ImportingSources)
			require.Zero(t, row.RemainingAfterMigration)
		}
	}
}
