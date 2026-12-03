/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package expstd_test

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moderneinc/recipes-go/recipes/migration/expstd"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
	"github.com/stretchr/testify/require"
)

func runExpTrees(t *testing.T, r recipe.ScanningRecipe, trees []java.Tree) ([]java.Tree, *recipe.InMemoryDataTableStore) {
	t.Helper()
	ctx := recipe.NewExecutionContext()
	store := recipe.NewInMemoryDataTableStore()
	ctx.PutMessage(recipe.DataTableStoreKey, store)
	acc := r.InitialValue(ctx)
	scan := r.Scanner(acc)
	for _, tree := range trees {
		scan.Visit(tree, ctx)
	}
	out := make([]java.Tree, len(trees))
	for i, tree := range trees {
		v := r.EditorWithData(acc)
		out[i] = visitor.DrainAfterVisits(v, v.Visit(tree, ctx), ctx)
	}
	return out, store
}

func parseExpModuleWithResolution(t *testing.T, name string, marker *golang.GoResolutionResult) *golang.GoMod {
	t.Helper()
	gm, err := parser.ParseGoModFile(name, expMod("1.23"))
	require.NoError(t, err)
	if marker != nil {
		gm = gm.WithMarkers(java.MakeMarkers(marker.Ident, []java.Marker{*marker}))
	}
	return gm
}

func parseExpGoSource(t *testing.T, name, source string) java.Tree {
	t.Helper()
	cu, err := parser.NewGoParser().Parse(name, source)
	require.NoError(t, err)
	return cu
}

// Exercise the public scanner/editor lifecycle independently for every recipe.
// In particular, audit does not borrow the transformation's accumulator.
func TestExpResolutionEvidenceAndAudit(t *testing.T) {
	for _, state := range []string{"missing", "zero", "unknown", "sum-only", "incomplete", "empty-resolved", "excludes-exp", "selected-pruned", "selected-replaced"} {
		for _, source := range []struct {
			name, text string
			remains    bool
		}{
			{"empty", "package p\n", false},
			{"migrates", "package p\nimport \"golang.org/x/exp/slices\"\nfunc f(s []int)bool{return slices.Contains(s,1)}\n", false},
			{"unsupported", "package p\nimport _ \"golang.org/x/exp/rand\"\n", true},
		} {
			for _, failed := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/failed=%t", state, source.name, failed), func(t *testing.T) {
					marker := golang.NewGoResolutionResult("example.com/app", "1.23", "", "root/go.mod")
					marker.ResolutionStatus = golang.GoResolutionResolved
					// A similarly prefixed module must not masquerade as x/exp.
					marker.ResolvedDependencies = []golang.GoResolvedDependency{{ModulePath: "golang.org/x/experimental", Version: "v1.0.0"}}
					switch state {
					case "zero":
						marker.ResolutionStatus = ""
					case "unknown":
						marker.ResolutionStatus = "FUTURE_STATUS"
					case "sum-only":
						marker.ResolutionStatus = golang.GoResolutionGoSumOnly
					case "incomplete":
						marker.ResolutionStatus = golang.GoResolutionIncomplete
						marker.UnresolvedImports = []string{"example.com/missing"}
					case "empty-resolved":
						marker.ResolvedDependencies = nil
					case "selected-pruned", "selected-replaced":
						dep := golang.GoResolvedDependency{ModulePath: "golang.org/x/exp", Version: "v0.0.2"}
						if state == "selected-replaced" {
							dep.ReplacePath = "../local-exp"
						}
						marker.ResolvedDependencies = append(marker.ResolvedDependencies, dep)
					}
					var mp *golang.GoResolutionResult = &marker
					if state == "missing" {
						mp = nil
					}
					gm := parseExpModuleWithResolution(t, "root/go.mod", mp)
					trees := []java.Tree{parseExpGoSource(t, "root/main.go", source.text), gm}
					if failed {
						trees = append(trees, java.NewParseError("root/bad.go", "invalid", fmt.Errorf("parse failure")))
					}
					auditOut, store := runExpTrees(t, &expstd.AuditXExpModules{}, trees)
					for i := range trees {
						require.Same(t, trees[i], auditOut[i])
					}
					rows := store.GetRows(expstd.XExpModuleTable.Descriptor().Name, "")
					require.Len(t, rows, 1)
					row := rows[0].(expstd.XExpModuleRow)
					wantAfter := state == "excludes-exp" && !failed && !source.remains
					wantNow := wantAfter && source.name == "empty"
					require.Equal(t, wantNow, row.RemoveNow)
					require.Equal(t, wantAfter, row.RemoveAfterMigration)
					require.Equal(t, 1, row.ParsedSources)
					require.Equal(t, failed, row.UnparsedInputs == 1)
					require.Equal(t, !wantAfter, row.RemovalHoldReason != "")
					for _, composite := range []bool{false, true} {
						var r recipe.ScanningRecipe = &expstd.RemoveXExpDependency{}
						want := wantNow
						if composite {
							r = &expstd.MigrateXExpToStdlib{}
							want = wantAfter
						}
						out, _ := runExpTrees(t, r, trees)
						require.Equal(t, want, printer.Print(out[1]) != printer.Print(gm))
						if !want {
							require.Same(t, gm, out[1])
						}
						if composite && source.name == "migrates" {
							require.NotContains(t, printer.Print(out[0]), "golang.org/x/exp")
						}
					}
				})
			}
		}
	}
}

// Failed nested go.mod files are ownership boundaries, even when seen after
// sources. Outside/sibling/non-Go failures must not poison the parent module.
func TestExpFailedModuleBoundaries(t *testing.T) {
	source := "package p\nimport \"golang.org/x/exp/slices\"\nfunc f(s []int)bool{return slices.Contains(s,1)}\n"
	for _, windows := range []bool{false, true} {
		for _, reverse := range []bool{false, true} {
			t.Run(fmt.Sprintf("windows=%t/reverse=%t", windows, reverse), func(t *testing.T) {
				norm := func(p string) string {
					if windows {
						return strings.ReplaceAll(p, "/", "\\")
					}
					return "./" + p
				}
				marker := golang.NewGoResolutionResult("example.com/app", "1.23", "", norm("root/go.mod"))
				marker.ResolutionStatus = golang.GoResolutionResolved
				marker.ResolvedDependencies = []golang.GoResolvedDependency{{ModulePath: "example.com/other", Version: "v1.0.0"}}
				gm := parseExpModuleWithResolution(t, norm("root/go.mod"), &marker)
				trees := []java.Tree{
					parseExpGoSource(t, norm("root/nested/child.go"), source),
					parseExpGoSource(t, norm("root/nested2/sibling.go"), source),
					parseExpGoSource(t, norm("root/good.go"), "package p\n"),
					java.NewParseError(norm("root/nested/go.mod"), "module ???", fmt.Errorf("bad module")),
					java.NewParseError(norm("root/nested/bad.go"), "invalid", fmt.Errorf("bad Go")),
					java.NewParseError(norm("root2/bad.go"), "invalid", fmt.Errorf("sibling")),
					java.NewParseError(norm("root/bad.txt"), "invalid", fmt.Errorf("non-Go")),
					gm,
				}
				if reverse {
					for i, j := 0, len(trees)-1; i < j; i, j = i+1, j-1 {
						trees[i], trees[j] = trees[j], trees[i]
					}
				}
				for _, r := range []recipe.ScanningRecipe{&expstd.MigrateXExpToStdlib{}, &expstd.MigrateXExpSlicesToStdlib{}} {
					out, _ := runExpTrees(t, r, trees)
					for i, tree := range trees {
						if cu, ok := tree.(*golang.CompilationUnit); ok {
							if strings.Contains(strings.ReplaceAll(cu.SourcePath, "\\", "/"), "/nested/") {
								require.Same(t, tree, out[i])
							} else if strings.Contains(cu.SourcePath, "sibling.go") {
								require.NotContains(t, printer.Print(out[i]), "golang.org/x/exp")
							}
						}
					}
				}
				_, store := runExpTrees(t, &expstd.AuditXExpModules{}, trees)
				rows := store.GetRows(expstd.XExpModuleTable.Descriptor().Name, "")
				require.Len(t, rows, 1) // The failed module itself is not a parsed module row.
				row := rows[0].(expstd.XExpModuleRow)
				require.Equal(t, 2, row.ParsedSources)
				require.Zero(t, row.UnparsedInputs)
				require.True(t, row.RemoveAfterMigration)
				require.False(t, row.RemoveNow)
			})
		}
	}
}

func TestExpAuditCSV(t *testing.T) {
	dir := t.TempDir()
	store, err := recipe.NewCsvDataTableStore(dir)
	require.NoError(t, err)
	ctx := recipe.NewExecutionContext()
	ctx.PutMessage(recipe.DataTableStoreKey, store)
	r := &expstd.AuditXExpModules{}
	acc := r.InitialValue(ctx)
	gm := parseExpModuleWithResolution(t, "go.mod", nil)
	trees := []java.Tree{gm, parseExpGoSource(t, "a.go", "package p\n"), parseExpGoSource(t, "b.go", "package p\n"), java.NewParseError("bad.go", "invalid", fmt.Errorf("parse failure"))}
	scan := r.Scanner(acc)
	for _, tree := range trees {
		scan.Visit(tree, ctx)
	}
	r.EditorWithData(acc).Visit(gm, ctx)
	store.Close()
	b, err := os.ReadFile(filepath.Join(dir, expstd.XExpModuleTable.Descriptor().Name+".csv"))
	require.NoError(t, err)
	reader := csv.NewReader(strings.NewReader(string(b)))
	reader.Comment = '#'
	records, err := reader.ReadAll()
	require.NoError(t, err)
	require.Len(t, records, 2)
	actual := map[string]string{}
	for i, key := range records[0] {
		actual[key] = records[1][i]
	}
	require.Equal(t, "2", actual["parsedSources"])
	require.Equal(t, "1", actual["unparsedInputs"])
	require.Equal(t, "module has unparsed Go inputs", actual["removalHoldReason"])
	require.Equal(t, "false", actual["removeAfterMigration"])
}

// Populate resolution from the actual toolchain, not a hand-authored build list.
// The graph prunes mid's outgoing edges; absence of an incoming non-root edge
// to x/exp must not authorize erasing the explicitly selected version.
func TestExpNativePrunedGraph(t *testing.T) {
	if os.Getenv("COMPILE_TESTS") != "1" {
		t.Skip("set COMPILE_TESTS=1 for native Go checks")
	}
	dir := t.TempDir()
	mod := `module example.com/app

go 1.23
require (
 example.com/dep v0.0.0
 golang.org/x/exp v0.0.2
)
replace example.com/dep => ./dep
replace example.com/mid => ./mid
replace golang.org/x/exp v0.0.1 => ./exp-old
replace golang.org/x/exp v0.0.2 => ./exp-new
`
	source := "package app\nimport _ \"example.com/dep\"\n"
	writeExpModuleFiles(t, dir, map[string]string{
		"go.mod": mod, "main.go": source,
		"dep/go.mod":     "module example.com/dep\ngo 1.23\nrequire example.com/mid v0.0.0\n",
		"dep/dep.go":     "package dep\n",
		"mid/go.mod":     "module example.com/mid\ngo 1.23\nrequire golang.org/x/exp v0.0.1\n",
		"exp-old/go.mod": "module golang.org/x/exp\ngo 1.23\n",
		"exp-new/go.mod": "module golang.org/x/exp\ngo 1.23\n",
	})
	graph, err := runExpNativeGo(t, dir, "mod", "graph")
	require.NoError(t, err, graph)
	require.Contains(t, graph, "example.com/dep@v0.0.0 example.com/mid@v0.0.0")
	require.NotContains(t, graph, "example.com/mid@v0.0.0 golang.org/x/exp")
	list, err := runExpNativeGo(t, dir, "list", "-m", "-json", "all")
	require.NoError(t, err, list)
	marker := golang.NewGoResolutionResult("example.com/app", "1.23", "", "go.mod")
	marker.ResolutionStatus = golang.GoResolutionResolved
	decoder := json.NewDecoder(strings.NewReader(list))
	for {
		var m struct {
			Path, Version string
			Main          bool
			Replace       *struct{ Path, Version string }
		}
		err := decoder.Decode(&m)
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		dep := golang.GoResolvedDependency{ModulePath: m.Path, Version: m.Version, Main: m.Main}
		if m.Replace != nil {
			dep.ReplacePath = m.Replace.Path
			dep.ReplaceVersion = m.Replace.Version
		}
		marker.ResolvedDependencies = append(marker.ResolvedDependencies, dep)
	}
	require.Equal(t, "v0.0.2", marker.FindResolved("golang.org/x/exp").Version)
	gm, err := parser.ParseGoModFile("go.mod", mod)
	require.NoError(t, err)
	gm = gm.WithMarkers(java.MakeMarkers(marker.Ident, []java.Marker{marker}))
	trees := []java.Tree{gm, parseExpGoSource(t, "main.go", source)}
	for _, r := range []recipe.ScanningRecipe{&expstd.RemoveXExpDependency{}, &expstd.MigrateXExpToStdlib{}} {
		out, _ := runExpTrees(t, r, trees)
		require.Same(t, gm, out[0])
		require.Equal(t, mod, printer.Print(out[0]))
	}
	_, store := runExpTrees(t, &expstd.AuditXExpModules{}, trees)
	row := store.GetRows(expstd.XExpModuleTable.Descriptor().Name, "")[0].(expstd.XExpModuleRow)
	require.False(t, row.RemoveNow)
	require.False(t, row.RemoveAfterMigration)
	require.Equal(t, "x/exp remains in the selected module build list", row.RemovalHoldReason)
	result, err := runExpNativeGo(t, dir, "test", "-mod=readonly", "./...")
	require.NoError(t, err, result)
	t.Logf("native pruned graph:\n%s", graph)
}
