/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package expstd_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moderneinc/recipes-go/recipes/migration/expstd"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/stretchr/testify/require"
)

// Sources precede their modules in some orders; sibling names share a prefix,
// and an unknown nested version must not inherit the root's newer version.
func TestExpOwnershipPermutations(t *testing.T) {
	source := "package p\nimport \"golang.org/x/exp/slices\"\nfunc f(s []int)bool{return slices.Contains(s,1)}\n"
	files := []expFile{
		{"root/go.mod", expMod("1.23.0")},
		{"root/old/go.mod", expMod("")},
		{"root/old/main.go", source},
		{"root/older/main.go", source},
		{"outside/main.go", source},
	}
	for rotation := range files {
		for _, reverse := range []bool{false, true} {
			t.Run(fmt.Sprintf("rotation=%d/reverse=%t", rotation, reverse), func(t *testing.T) {
				ordered := append(append([]expFile{}, files[rotation:]...), files[:rotation]...)
				if reverse {
					for i, j := 0, len(ordered)-1; i < j; i, j = i+1, j-1 {
						ordered[i], ordered[j] = ordered[j], ordered[i]
					}
				}
				out := expRewrite(t, &expstd.MigrateXExpToStdlib{}, ordered...)
				require.Equal(t, source, out["root/old/main.go"])
				require.Equal(t, source, out["outside/main.go"])
				require.NotContains(t, out["root/older/main.go"], "golang.org/x/exp")
				require.Equal(t, expMod(""), out["root/old/go.mod"])
				require.Contains(t, out["root/go.mod"], "require golang.org/x/exp")
			})
		}
	}
}

// A parse failure is positive evidence of incomplete coverage, even if another
// source in the same module parsed successfully. It must veto dependency removal.
func TestExpParseErrorPreventsCleanup(t *testing.T) {
	for _, r := range []recipe.ScanningRecipe{&expstd.RemoveXExpDependency{}, &expstd.MigrateXExpToStdlib{}} {
		t.Run(r.Name(), func(t *testing.T) {
			ctx := recipe.NewExecutionContext()
			acc := r.InitialValue(ctx)
			scan := r.Scanner(acc)
			mod, err := parser.ParseGoModFile("go.mod", expMod("1.23"))
			require.NoError(t, err)
			mod = withExpResolution(mod, false)
			good, err := parser.NewGoParser().Parse("good.go", "package app\n")
			require.NoError(t, err)
			unparsed := java.NewParseError("unparsed.go", "package app\nimport _ \"golang.org/x/exp/rand\"\n", fmt.Errorf("unsupported parser input"))
			scan.Visit(good, ctx)
			scan.Visit(unparsed, ctx)
			scan.Visit(mod, ctx)
			out := r.EditorWithData(acc).Visit(mod, ctx)
			require.Equal(t, expMod("1.23"), printer.Print(out), "unparsed owned source may still import x/exp")
		})
	}
}

func TestExpAuditAndTransformationAgree(t *testing.T) {
	for _, version := range []string{"", "1.20", "1.21", "1.22", "1.23.0"} {
		for _, source := range []string{
			"package p\n",
			"package p\nimport _ \"golang.org/x/exp/rand\"\n",
			"package p\nimport . \"golang.org/x/exp/constraints\"\nfunc f[T Ordered](v T) T{return v}\n",
			"package p\nimport \"golang.org/x/exp/maps\"\nfunc f(m map[int]int)[]int{return maps.Keys(m)}\n",
			"package p\nimport (\"golang.org/x/exp/constraints\";\"golang.org/x/exp/slices\")\nfunc f[T constraints.Integer](s []T)bool{return slices.Contains(s,0)}\n",
		} {
			for _, indirect := range []bool{false, true} {
				mod := expMod(version)
				if indirect {
					mod = strings.TrimSuffix(mod, "\n") + " // indirect\n"
				}
				files := []expFile{{"main.go", source}, {"go.mod", mod}}
				ctx := recipe.NewExecutionContext()
				store := recipe.NewInMemoryDataTableStore()
				ctx.PutMessage(recipe.DataTableStoreKey, store)
				audit := expRewriteContext(t, &expstd.AuditXExpModules{}, ctx, files...)
				require.Equal(t, source, audit["main.go"])
				require.Equal(t, mod, audit["go.mod"])
				rows := store.GetRows(expstd.XExpModuleTable.Descriptor().Name, "")
				require.Len(t, rows, 1)
				row := rows[0].(expstd.XExpModuleRow)
				standalone := expRewrite(t, &expstd.RemoveXExpDependency{}, files...)
				composite := expRewrite(t, &expstd.MigrateXExpToStdlib{}, files...)
				require.Equal(t, standalone["go.mod"] != mod, row.RemoveNow)
				require.Equal(t, composite["go.mod"] != mod, row.RemoveAfterMigration)
				require.Equal(t, strings.Contains(composite["main.go"], "golang.org/x/exp/"), row.RemainingAfterMigration == 1)
			}
		}
	}
}

func writeExpModuleFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, source := range files {
		name = filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(name), 0755))
		require.NoError(t, os.WriteFile(name, []byte(source), 0644))
	}
}

func runExpNativeGo(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOTOOLCHAIN=go1.23.12")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// The imported dependency still needs x/exp after direct imports migrate.
// Removing the root requirement also loses a deliberate MVS version floor;
// running tidy afterwards cannot recover that floor. All dependencies here are
// local replacements, so the result is independent of registry contents.
func TestExpNativeTransitiveVersionFloor(t *testing.T) {
	if os.Getenv("COMPILE_TESTS") != "1" {
		t.Skip("set COMPILE_TESTS=1 for native Go checks")
	}
	for _, composite := range []bool{false, true} {
		t.Run(fmt.Sprintf("composite=%t", composite), func(t *testing.T) {
			dir := t.TempDir()
			mod := `module example.com/app

go 1.23

require (
	example.com/dep v0.0.0
	golang.org/x/exp v0.0.2
)

replace example.com/dep => ./dep
replace golang.org/x/exp v0.0.1 => ./exp-old
replace golang.org/x/exp v0.0.2 => ./exp-new
`
			source := "package app\nimport \"example.com/dep\"\nvar Version = dep.Version\n"
			var r recipe.ScanningRecipe = &expstd.RemoveXExpDependency{}
			if composite {
				r = &expstd.MigrateXExpToStdlib{}
				source = "package app\nimport (\"example.com/dep\"; \"golang.org/x/exp/slices\")\nvar Version = dep.Version\nfunc Contains(s []int)bool{return slices.Contains(s,1)}\n"
			}
			files := map[string]string{
				"go.mod": mod, "main.go": source,
				"main_test.go": "package app\nimport \"testing\"\nfunc TestVersion(t *testing.T){if Version!=2{t.Fatalf(\"dependency downgraded to %d\",Version)}}\n",
				"dep/go.mod":   "module example.com/dep\ngo 1.23\nrequire golang.org/x/exp v0.0.1\n",
				"dep/dep.go":   "package dep\nimport \"golang.org/x/exp/rand\"\nconst Version = rand.Version\n",
			}
			for version, name := range []string{"exp-old", "exp-new"} {
				files[name+"/go.mod"] = "module golang.org/x/exp\ngo 1.23\n"
				files[name+"/rand/rand.go"] = fmt.Sprintf("package rand\nconst Version = %d\n", version+1)
				files[name+"/slices/slices.go"] = "package slices\nfunc Contains[T comparable](s []T,v T)bool{for _,x:=range s{if x==v{return true}};return false}\n"
			}
			writeExpModuleFiles(t, dir, files)
			before, err := runExpNativeGo(t, dir, "test", "-mod=readonly", "./...")
			require.NoError(t, err, "baseline: %s", before)
			out := expRewrite(t, r, expFile{"go.mod", mod}, expFile{"main.go", source}, expFile{"main_test.go", files["main_test.go"]})
			writeExpModuleFiles(t, dir, out)
			tidy, err := runExpNativeGo(t, dir, "mod", "tidy")
			require.NoError(t, err, "tidy: %s", tidy)
			after, err := runExpNativeGo(t, dir, "test", "-mod=readonly", "./...")
			require.NoError(t, err, "migration must preserve the transitive version floor, including after tidy: %s", after)
		})
	}
}

func TestExpNativeTabBuildConstraint(t *testing.T) {
	if os.Getenv("COMPILE_TESTS") != "1" {
		t.Skip("set COMPILE_TESTS=1 for native Go checks")
	}
	source := "//go:build\tgo1.22\n\npackage app\nimport \"golang.org/x/exp/maps\"\nfunc f(m map[int]int){for _,k:=range maps.Keys(m){_ = k}}\n"
	mod := expMod("1.23")
	out := expRewrite(t, &expstd.MigrateXExpToStdlib{}, expFile{"go.mod", mod}, expFile{"main.go", source})
	for _, after := range []bool{false, true} {
		dir := t.TempDir()
		files := map[string]string{"go.mod": mod, "main.go": source}
		if after {
			files = out
		}
		writeExpModuleFiles(t, dir, files)
		download, err := runExpNativeGo(t, dir, "mod", "download", "all")
		require.NoError(t, err, "%s", download)
		result, err := runExpNativeGo(t, dir, "test", "-mod=readonly", "./...")
		require.NoError(t, err, "after=%t: %s", after, result)
	}
}

func withExpResolution(mod *golang.GoMod, selected bool) *golang.GoMod {
	resolved := golang.NewGoResolutionResult("example.com/app", "1.23", "", mod.SourcePath)
	resolved.ResolutionStatus = golang.GoResolutionResolved
	resolved.ResolvedDependencies = []golang.GoResolvedDependency{{ModulePath: "example.com/dependency", Version: "v1.0.0"}}
	if selected {
		resolved.ResolvedDependencies = append(resolved.ResolvedDependencies, golang.GoResolvedDependency{ModulePath: "golang.org/x/exp", Version: "v0.0.2"})
	}
	return mod.WithMarkers(java.MakeMarkers(resolved.Ident, []java.Marker{resolved}))
}

func TestExpCleanupRequiresResolvedAbsence(t *testing.T) {
	for _, selected := range []bool{false, true} {
		for _, failed := range []bool{false, true} {
			for _, r := range []recipe.ScanningRecipe{&expstd.RemoveXExpDependency{}, &expstd.MigrateXExpToStdlib{}} {
				t.Run(fmt.Sprintf("%s/selected=%t/failed=%t", r.Name(), selected, failed), func(t *testing.T) {
					ctx := recipe.NewExecutionContext()
					acc := r.InitialValue(ctx)
					scan := r.Scanner(acc)
					mod, err := parser.ParseGoModFile("go.mod", expMod("1.23"))
					require.NoError(t, err)
					mod = withExpResolution(mod, selected)
					good, err := parser.NewGoParser().Parse("good.go", "package p")
					require.NoError(t, err)
					scan.Visit(mod, ctx)
					scan.Visit(good, ctx)
					if failed {
						scan.Visit(java.NewParseError("broken.go", "invalid", fmt.Errorf("unsupported")), ctx)
					}
					after := printer.Print(r.EditorWithData(acc).Visit(mod, ctx))
					require.Equal(t, !selected && !failed, !strings.Contains(after, "require golang.org/x/exp"))
					// The audit shares source ownership and must report why removal is held.
					audit := &expstd.AuditXExpModules{}
					store := recipe.NewInMemoryDataTableStore()
					ctx.PutMessage(recipe.DataTableStoreKey, store)
					audit.EditorWithData(acc).Visit(mod, ctx)
					row := store.GetRows(expstd.XExpModuleTable.Descriptor().Name, "")[0].(expstd.XExpModuleRow)
					require.Equal(t, !selected && !failed, row.RemoveAfterMigration)
					if failed {
						require.Equal(t, 1, row.UnparsedInputs)
						require.Contains(t, row.RemovalHoldReason, "unparsed")
					}
					if selected && !failed {
						require.Contains(t, row.RemovalHoldReason, "selected module build list")
					}
				})
			}
		}
	}
}
