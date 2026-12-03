/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package expstd_test

import (
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moderneinc/recipes-go/recipes/migration/expstd"
	lstparser "github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
	"github.com/stretchr/testify/require"
)

// EXPSTD_REVIEW_COSMO must be a disposable isolated checkout: this test applies
// the composite's actual output there. The git manifest includes build-tagged,
// generated and test sources, rather than just the host's buildable packages.
func TestExpReviewCosmoTrackedSources(t *testing.T) {
	dir := os.Getenv("EXPSTD_REVIEW_COSMO")
	if dir == "" {
		t.Skip("set EXPSTD_REVIEW_COSMO to a disposable Cosmo checkout")
	}
	cmd := exec.Command("git", "ls-files", "-z", "*.go", "go.mod", "**/go.mod")
	cmd.Dir = dir
	manifest, err := cmd.Output()
	require.NoError(t, err)
	ctx := recipe.NewExecutionContext()
	store := recipe.NewInMemoryDataTableStore()
	ctx.PutMessage(recipe.DataTableStoreKey, store)
	audit := &expstd.AuditXExpModules{}
	acc := audit.InitialValue(ctx)
	scan := audit.Scanner(acc)
	var trees []java.Tree
	var files []expFile
	goFiles, mods := 0, 0
	for _, name := range strings.Split(strings.TrimSuffix(string(manifest), "\x00"), "\x00") {
		data, err := os.ReadFile(filepath.Join(dir, name))
		require.NoError(t, err)
		var tree java.Tree
		if filepath.Base(name) == "go.mod" {
			tree, err = lstparser.ParseGoModFile(name, string(data))
			mods++
		} else {
			tree, err = lstparser.NewGoParser().Parse(name, string(data))
			goFiles++
		}
		require.NoError(t, err, "%s", name)
		require.Equal(t, string(data), printer.Print(tree), "round trip %s", name)
		scan.Visit(tree, ctx)
		trees = append(trees, tree)
		files = append(files, expFile{name, string(data)})
	}
	t.Logf("complete tracked coverage: %d Go sources, %d modules", goFiles, mods)
	for i, tree := range trees {
		require.Same(t, tree, audit.EditorWithData(acc).Visit(tree, ctx), "audit edited %s", files[i].path)
	}
	rows := store.GetRows(expstd.XExpModuleTable.Descriptor().Name, "")
	for _, row := range rows {
		t.Logf("audit: %+v", row)
	}
	composite := &expstd.MigrateXExpToStdlib{}
	changed := 0
	for i, tree := range trees {
		v := composite.EditorWithData(acc)
		out := printer.Print(visitor.DrainAfterVisits(v, v.Visit(tree, ctx), ctx))
		if out == files[i].source {
			continue
		}
		changed++
		t.Logf("changed: %s", files[i].path)
		if strings.HasSuffix(files[i].path, ".go") {
			_, err := parser.ParseFile(token.NewFileSet(), files[i].path, out, parser.AllErrors)
			require.NoError(t, err, "native syntax %s", files[i].path)
		}
		require.NoError(t, os.WriteFile(filepath.Join(dir, files[i].path), []byte(out), 0644))
	}
	t.Logf("changed %d files", changed)
}
