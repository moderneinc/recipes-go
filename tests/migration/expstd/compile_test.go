/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package expstd_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/moderneinc/recipes-go/recipes/migration/expstd"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/stretchr/testify/require"
)

// These controls compile recipe output with the module's supported Go toolchain.
func TestExpNativeCompatibility(t *testing.T) {
	if os.Getenv("COMPILE_TESTS") != "1" {
		t.Skip("set COMPILE_TESTS=1 to download modules and Go toolchains")
	}
	slices := `package p
import "golang.org/x/exp/slices"
func f(s []int)bool{return slices.Contains(s,1)}
`
	ranged := `//go:build go1.21

package p
import "golang.org/x/exp/maps"
func f(m map[string]int){for _, k := range maps.Keys(m){_ = k}}
`
	for _, c := range []struct {
		name, toolchain string
		r               recipe.ScanningRecipe
		files           []expFile
		module, source  string
	}{
		{"sibling modules", "go1.20.14", &expstd.MigrateXExpToStdlib{}, []expFile{{"legacy/go.mod", expMod("1.20")}, {"modern/go.mod", expMod("1.23")}, {"legacy/main.go", slices}}, "legacy/go.mod", "legacy/main.go"},
		{"standalone cleanup", "go1.23.12", &expstd.RemoveXExpDependency{}, []expFile{{"go.mod", expMod("1.23")}, {"main.go", slices}}, "go.mod", "main.go"},
		{"iterator language version", "go1.23.12", &expstd.MigrateXExpToStdlib{}, []expFile{{"go.mod", expMod("1.23")}, {"main.go", ranged}}, "go.mod", "main.go"},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := expRewrite(t, c.r, c.files...)
			for _, after := range []bool{false, true} {
				dir := t.TempDir()
				files := map[string]string{}
				for _, f := range c.files {
					files[f.path] = f.source
				}
				if after {
					files = out
				}
				require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte(files[c.module]), 0644))
				require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte(files[c.source]), 0644))
				cmd := exec.Command("go", "mod", "download", "all")
				cmd.Dir = dir
				cmd.Env = append(os.Environ(), "GOWORK=off", "GOTOOLCHAIN="+c.toolchain)
				output, err := cmd.CombinedOutput()
				require.NoError(t, err, "download after=%t: %s", after, output)
				cmd = exec.Command("go", "test", "-mod=readonly", "./...")
				cmd.Dir = dir
				cmd.Env = append(os.Environ(), "GOWORK=off", "GOTOOLCHAIN="+c.toolchain)
				output, err = cmd.CombinedOutput()
				require.NoError(t, err, "after=%t: %s", after, output)
			}
		})
	}
}
