/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style_test

import (
	"fmt"
	"go/ast"
	"go/importer"
	goparser "go/parser"
	"go/token"
	"go/types"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moderneinc/recipes-go/recipes/style"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
	"github.com/stretchr/testify/require"
)

// Independent compiler oracle: a syntactically plausible fixture is insufficient
// evidence for a binding guard. Check the whole same-package fixture with Go.
func quinnTypeCheck(t *testing.T, sources ...string) {
	t.Helper()
	fs := token.NewFileSet()
	files := make([]*ast.File, len(sources))
	for i, source := range sources {
		var err error
		files[i], err = goparser.ParseFile(fs, "fixture.go", source, goparser.ParseComments)
		require.NoError(t, err)
	}
	_, err := (&types.Config{Importer: importer.Default()}).Check("example.com/app", fs, files, nil)
	require.NoError(t, err)
}

func TestQuinnSeedBindingAndEffects(t *testing.T) {
	cases := []struct {
		name, source, sibling string
		global                bool
	}{
		{"same-package receiver", `package main; import "time"; func f() { rand.Seed(time.Now().UnixNano()) }`, `package main; var rand generator; type generator struct{}; func (generator) Seed(int64) { println("effect") }`, false},
		{"same-package function field", `package main; import "time"; func f() { rand.Seed(time.Now().UnixNano()) }`, `package main; var rand = struct { Seed func(int64) }{func(int64) { println("effect") }}`, false},
		{"shadowed import", `package main; import ("math/rand"; "time"); var _ = rand.Int; func f() { rand := generator{}; rand.Seed(time.Now().UnixNano()) }`, `package main; type generator struct{}; func (generator) Seed(int64) { println("effect") }`, false},
		{"captured shadow", `package main; import ("math/rand"; "time"); var _ = rand.Int; func f() { rand := generator{}; func() { rand.Seed(time.Now().UnixNano()) }() }`, `package main; type generator struct{}; func (generator) Seed(int64) { println("effect") }`, false},
		{"clock callback", `package main; import ("math/rand"; "time"); func f() { time := struct { Now func() time.Time }{func() time.Time { println("effect"); return time.Now() }}; rand.Seed(time.Now().UnixNano()) }`, "", true},
		{"same-package clock", `package main; import "math/rand"; func f() { rand.Seed(time.Now().UnixNano()) }`, `package main; import clock "time"; var time fakeClock; type fakeClock struct{}; func (fakeClock) Now() clock.Time { println("effect"); return clock.Now() }`, true},
		{"clock return alias", `package main; import ("math/rand"; "time"); type instant = time.Time; func now() instant { println("effect"); return time.Now() }; func f() { rand.Seed(now().UnixNano()) }`, "", true},
		{"clock wrapper", `package main; import ("math/rand"; "time"); func f() { rand.Seed(func() int64 { println("effect"); return time.Now().UnixNano() }()) }`, "", true},
		{"different precision", `package main; import ("math/rand"; "time"); func f() { rand.Seed(time.Now().Unix()) }`, "", true},
		{"converted clock", `package main; import ("math/rand"; "time"); func f() { rand.Seed(int64(time.Now().UnixNano())) }`, "", true},
		{"parenthesized clock", `package main; import ("math/rand"; "time"); func f() { rand.Seed((time.Now().UnixNano())) }`, "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sources := []string{formattedSeed(t, c.source)}
			specs := []test.Sources{test.Golang(sources[0]).WithPath("main.go")}
			if c.sibling != "" {
				sources = append(sources, formattedSeed(t, c.sibling))
				specs = append(specs, test.Golang(sources[1]).WithPath("sibling.go"))
			}
			quinnTypeCheck(t, sources...)
			specs = append(specs, test.GoMod("module example.com/app\n\ngo 1.24\n"))
			test.NewRecipeSpec().WithRecipe(&style.RemoveDeprecatedRandSeed{}).RewriteRun(t, test.GoProject("app", specs...))
			audit := test.NewRecipeSpec().WithRecipe(&style.AuditGlobalRandomSeeding{})
			ctx := recipe.NewExecutionContext()
			audit.WithExecutionContext(ctx)
			audit.RewriteRun(t, test.GoProject("app", specs...))
			store := ctx.GetMessageOrDefault(recipe.DataTableStoreKey, nil).(recipe.DataTableStore)
			rows := store.GetRows(style.GlobalRandomSeedingTable.Descriptor().Name, style.GlobalRandomSeedingTable.Group())
			if !c.global {
				require.Empty(t, rows)
				return
			}
			require.Len(t, rows, 1)
			row := rows[0].(style.GlobalRandomSeedingRow)
			require.False(t, row.Eligible)
			require.Equal(t, "seed argument must be preserved", row.HoldReason)
		})
	}
}

// Exercise the public scanning/editor lifecycle, including scheduled import
// cleanup, while retaining the exact printed output for native compiler checks.
func quinnSeedRewrite(t *testing.T, source string) string {
	t.Helper()
	cu, err := parser.NewGoParser().Parse("app/main.go", source)
	require.NoError(t, err)
	require.Equal(t, source, printer.Print(cu), "parser must preserve the original fixture")
	gm, err := parser.ParseGoModFile("app/go.mod", "module example.com/app\n\ngo 1.24\n")
	require.NoError(t, err)
	r := &style.RemoveDeprecatedRandSeed{}
	ctx := recipe.NewExecutionContext()
	acc := r.InitialValue(ctx)
	scan := r.Scanner(acc)
	scan.Visit(gm, ctx)
	scan.Visit(cu, ctx)
	edit := r.EditorWithData(acc)
	var after java.Tree = edit.Visit(cu, ctx)
	after = visitor.DrainAfterVisits(edit, after, ctx)
	require.Equal(t, source, printer.Print(cu), "rewriting must not mutate the input tree")
	return printer.Print(after)
}

func TestQuinnSeedDeletionNativeSyntaxAndComments(t *testing.T) {
	cases := map[string]string{
		"semicolon":             `func f() { println("before"); rand.Seed(time.Now().UnixNano()); println("after") }`,
		"adjacent":              "func f() {\nrand.Seed(time.Now().UnixNano())\nrand.Seed(time.Now().UnixNano())\n}",
		"inline block comments": `func f() { /*a*/rand.Seed(/*b*/time.Now(/*c*/).UnixNano(/*d*/))/*e*/; println("after") }`,
		"line comments":         "func f() {\n//a\nrand.Seed(//b\ntime.Now().UnixNano(),//c\n)//d\nprintln(\"after\")\n}",
		"comma block comments":  `func f() { /*a*/rand.Seed(/*b*/time.Now(/*c*/).UnixNano(/*d*/)/*e*/,/*f*/)/*g*/; println("after") }`,
		"comma mixed comments":  "func f() {\n//a\nrand.Seed(/*b*/time.Now(/*c*/).UnixNano(/*d*/) /*e*/, //f\n/*g*/) //h\nprintln(\"after\")\n}",
		"switch fallthrough":    `func f() { switch 1 { case 1: rand.Seed(time.Now().UnixNano()); fallthrough; default: println("after") } }`,
		"type switch":           `func f(x any) { switch x.(type) { case int: rand.Seed(time.Now().UnixNano()); default: println("after") } }`,
		"select":                `func f(ch chan int) { select { case ch <- 1: rand.Seed(time.Now().UnixNano()); default: rand.Seed(time.Now().UnixNano()) } }`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			source := "package main\nimport (\"math/rand\"; \"time\")\n" + body + "\n"
			quinnTypeCheck(t, source)
			after := quinnSeedRewrite(t, source)
			require.NotContains(t, after, "rand.Seed")
			quinnTypeCheck(t, after)
			require.Equal(t, after, quinnSeedRewrite(t, after), "second run changes output")
			// Compare comment text independently of whitespace/attachment choices.
			comments := func(s string) []string {
				fs := token.NewFileSet()
				f, e := goparser.ParseFile(fs, "main.go", s, goparser.ParseComments)
				require.NoError(t, e)
				var out []string
				for _, g := range f.Comments {
					for _, c := range g.List {
						out = append(out, c.Text)
					}
				}
				return out
			}
			require.Equal(t, comments(source), comments(after), "rewritten source:\n%s", after)
		})
	}
}

func TestQuinnSeedControlSlots(t *testing.T) {
	for _, stmt := range []string{
		`for ; false; rand.Seed(time.Now().UnixNano()) {}`,
		`switch rand.Seed(time.Now().UnixNano()); 1 { default: }`,
		`(rand.Seed)(time.Now().UnixNano())`,
	} {
		t.Run(stmt, func(t *testing.T) {
			source := formattedSeed(t, `package main; import ("math/rand"; "time"); func f() { `+stmt+` }`)
			quinnTypeCheck(t, source)
			require.Equal(t, source, quinnSeedRewrite(t, source))
		})
	}
}

func TestQuinnSeedModuleIsolation(t *testing.T) {
	const source = "package main\nimport (\"math/rand\"; \"time\")\nfunc f() { rand.Seed(time.Now().UnixNano()) }\n"
	audit := test.NewRecipeSpec().WithRecipe(&style.AuditGlobalRandomSeeding{})
	test.ExpectDataTable(audit, style.GlobalRandomSeedingTable, func(t *testing.T, rows []style.GlobalRandomSeedingRow) {
		require.Len(t, rows, 4)
		for _, row := range rows {
			switch {
			case strings.Contains(row.SourcePath, "child/"):
				require.Equal(t, "1.24", row.ModuleGoVersion)
				require.True(t, row.Eligible)
			case strings.Contains(row.SourcePath, "childish/"):
				require.Equal(t, "1.19", row.ModuleGoVersion)
				require.False(t, row.Eligible)
			case strings.Contains(row.SourcePath, "missing/"):
				require.Empty(t, row.ModuleGoVersion)
				require.False(t, row.Eligible)
			default:
				require.Equal(t, "1.19", row.ModuleGoVersion)
				require.False(t, row.Eligible)
			}
		}
	})
	audit.RewriteRun(t, test.GoProject("app",
		test.GoMod("module example.com/app\n\ngo 1.19\n"),
		test.GoMod("module example.com/child\n\ngo 1.24\n").WithPath("child/go.mod"),
		test.GoMod("module example.com/missing\n").WithPath("missing/go.mod"),
		test.Golang(source).WithPath("main.go"), test.Golang(source).WithPath("child/main.go"),
		test.Golang(source).WithPath("childish/main.go"), test.Golang(source).WithPath("missing/main.go")))
}

func TestQuinnSeedCompatibilityMatrix(t *testing.T) {
	const clock = "package main\nimport (\"math/rand\"; \"time\")\nfunc f() { rand.Seed(time.Now().UnixNano()) }\n"
	for _, c := range []struct {
		name, mod, config string
		eligible          bool
	}{
		{"go120", "go 1.20", "", true},
		{"go124", "go 1.24", "", true},
		{"default reset", "go 1.24\ngodebug default=go1.19", "", false},
		{"autoseed enabled", "go 1.24\ngodebug randautoseed=1", "", true},
		{"seed nop disabled", "go 1.24\ngodebug randseednop=0", "", false},
		{"block autoseed disabled", "go 1.24\ngodebug (\n randautoseed=0\n)", "", false},
		{"cross file directive", "go 1.24", "//go:debug randseednop=0\npackage main\n", false},
		{"cross package runtime", "go 1.24", "package config; import \"os\"; func init() { os.Setenv(\"GODEBUG\", \"randseednop=0\") }", false},
		{"unknown env key", "go 1.24", "package config; import \"os\"; func set(key string) { os.Setenv(key, \"1\") }", false},
		{"unrelated env key", "go 1.24", "package config; import \"os\"; func set(value string) { os.Setenv(\"OTHER\", value) }", true},
		{"unrelated debug", "go 1.24", "package config; import \"os\"; func init() { os.Setenv(\"GODEBUG\", \"panicnil=1\") }", true},
		{"unknown debug", "go 1.24", "package config; import \"os\"; func set(value string) { os.Setenv(\"GODEBUG\", value) }", false},
		{"constant debug key", "go 1.24", "package config; import \"os\"; const key = \"GODEBUG\"; func init() { os.Setenv(key, \"randautoseed=0\") }", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			specs := []test.Sources{test.GoMod("module example.com/app\n\n" + c.mod + "\n"), test.Golang(clock).WithPath("main.go")}
			if c.config != "" {
				specs = append(specs, test.Golang(formattedSeed(t, c.config)).WithPath("config/config.go"))
			}
			audit := test.NewRecipeSpec().WithRecipe(&style.AuditGlobalRandomSeeding{})
			test.ExpectDataTable(audit, style.GlobalRandomSeedingTable, func(t *testing.T, rows []style.GlobalRandomSeedingRow) {
				require.Len(t, rows, 1)
				require.Equal(t, c.eligible, rows[0].Eligible)
				if !c.eligible {
					require.NotEmpty(t, rows[0].HoldReason)
				}
			})
			audit.RewriteRun(t, test.GoProject("app", specs...))
			if !c.eligible {
				test.NewRecipeSpec().WithRecipe(&style.RemoveDeprecatedRandSeed{}).RewriteRun(t, test.GoProject("app", specs...))
			}
		})
	}
}

// Opt in because this test downloads and executes three exact Go toolchains.
// It proves the runtime/module/workspace rules separately from recipe matching.
func TestQuinnSeedRuntimeCompatibility(t *testing.T) {
	if os.Getenv("QUINN_SEED_RUNTIME") != "1" {
		t.Skip("set QUINN_SEED_RUNTIME=1 to run native toolchain controls")
	}
	const source = `package main
import ("fmt"; "math/rand")
var calls int
func seed() int64 { calls++; return 9 }
func main() { rand.Seed(seed()); a:=rand.Int63(); rand.Seed(seed()); b:=rand.Int63(); fmt.Printf("%d %d %d\n", calls,a,b) }
`
	for _, c := range []struct {
		name, toolchain, version, modDebug, directive, work, env string
		honored                                                  bool
	}{
		{"Go120 default", "go1.20.14", "1.20", "", "", "", "", true},
		{"Go124 old module", "go1.24.0", "1.20", "", "", "", "", true},
		{"Go124 new module", "go1.24.0", "1.24", "", "", "", "randautoseed=0", false},
		{"Go125 old module", "go1.25.0", "1.20", "", "", "", "", true},
		{"Go125 new module", "go1.25.0", "1.24", "", "", "", "randautoseed=0", false},
		{"module restores seed", "go1.25.0", "1.24", "godebug randseednop=0\n", "", "", "", true},
		{"directive overrides module", "go1.25.0", "1.24", "godebug randseednop=1\n", "//go:debug randseednop=0\n", "", "", true},
		{"workspace overrides module", "go1.25.0", "1.24", "godebug randseednop=1\n", "", "go 1.25.0\nuse .\ngodebug randseednop=0\n", "", true},
		{"environment overrides directive", "go1.25.0", "1.24", "", "//go:debug randseednop=1\n", "", "randseednop=0", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/native\n\ngo "+c.version+"\n"+c.modDebug), 0600))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte(c.directive+source), 0600))
			workspace := "off"
			if c.work != "" {
				workspace = filepath.Join(dir, "go.work")
				require.NoError(t, os.WriteFile(workspace, []byte(c.work), 0600))
			}
			cmd := exec.Command("go", "run", ".")
			cmd.Dir = dir
			for _, e := range os.Environ() {
				if !strings.HasPrefix(e, "GOTOOLCHAIN=") && !strings.HasPrefix(e, "GOWORK=") && !strings.HasPrefix(e, "GODEBUG=") {
					cmd.Env = append(cmd.Env, e)
				}
			}
			cmd.Env = append(cmd.Env, "GOTOOLCHAIN="+c.toolchain, "GOWORK="+workspace, "GODEBUG="+c.env)
			output, err := cmd.Output()
			if e, ok := err.(*exec.ExitError); ok {
				t.Log(string(e.Stderr))
			}
			require.NoError(t, err)
			r := rand.New(rand.NewSource(1))
			a, b := r.Int63(), r.Int63()
			if c.honored {
				a = rand.New(rand.NewSource(9)).Int63()
				b = a
			}
			require.Equal(t, fmt.Sprintf("2 %d %d\n", a, b), string(output))
			t.Logf("%s / go %s: seed honored=%v, argument evaluations=2", c.toolchain, c.version, c.honored)
		})
	}
}
