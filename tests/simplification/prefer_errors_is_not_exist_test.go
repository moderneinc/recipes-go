/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package simplification_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/moderneinc/recipes-go/recipes/simplification"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/template"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

func TestPreferErrorsIsNotExist(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&simplification.PreferErrorsIsForOsCheck{})
	spec.RewriteRun(t,
		test.GoMod("module example.com/test\n\ngo 1.13\n"),
		test.Golang(`
			package main

			import "os"

			func f(err error) bool {
				return os.IsNotExist(err)
			}
		`, `
			package main

			import (
				"errors"
				"os"
			)

			func f(err error) bool {
				return errors.Is(err, os.ErrNotExist)
			}
		`),
	)
}

func TestPreferErrorsIsExist(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&simplification.PreferErrorsIsForOsCheck{})
	spec.RewriteRun(t,
		test.GoMod("module example.com/test\n\ngo 1.13\n"),
		test.Golang(`
			package main

			import "os"

			func f(err error) bool {
				return os.IsExist(err)
			}
		`, `
			package main

			import (
				"errors"
				"os"
			)

			func f(err error) bool {
				return errors.Is(err, os.ErrExist)
			}
		`),
	)
}

func TestOsChecksHoldOldModule(t *testing.T) {
	test.NewRecipeSpec().WithRecipe(&simplification.PreferErrorsIsForOsCheck{}).RewriteRun(t,
		test.GoMod("module example.com/test\n\ngo 1.12\n"),
		test.Golang(`package main
import "os"
func f(err error) bool { return os.IsNotExist(err) }
`))
}
func TestOsChecksHoldLocalErrors(t *testing.T) {
	test.NewRecipeSpec().WithRecipe(&simplification.PreferErrorsIsForOsCheck{}).RewriteRun(t,
		test.GoMod("module example.com/test\n\ngo 1.13\n"),
		test.Golang(`package main
import "os"
func f(err error) bool { errors := []string{"failure"}; _ = errors; return os.IsNotExist(err) }
`))
}
func TestOsChecksIgnoreLookalike(t *testing.T) {
	test.NewRecipeSpec().WithRecipe(&simplification.PreferErrorsIsForOsCheck{}).RewriteRun(t,
		test.GoMod("module example.com/test\n\ngo 1.13\n"),
		test.Golang(`package main
type checker struct{}
func (checker) IsNotExist(error) bool { return true }
func f(err error) bool { os := checker{}; return os.IsNotExist(err) }
`))
}

func osCheckSpec() *test.RecipeSpec {
	return test.NewRecipeSpec().WithRecipe(&simplification.PreferErrorsIsForOsCheck{})
}

func TestOsChecksSafeBindings(t *testing.T) {
	for _, tc := range []struct{ name, imports, call, afterImports, afterCall string }{
		{"alias_os", `import disk "os"`, `disk.IsNotExist(err)`, "import (\n\t\"errors\"\n\tdisk \"os\"\n)", `errors.Is(err, disk.ErrNotExist)`},
		{"dot_os", `import . "os"`, `IsExist(err)`, "import (\n\t\"errors\"\n\t. \"os\"\n)", `errors.Is(err, ErrExist)`},
		{"alias_errors", "import (\n\te \"errors\"\n\t\"os\"\n)", `os.IsNotExist(e.New("x"))`, "import (\n\te \"errors\"\n\t\"os\"\n)", `e.Is(e.New("x"), os.ErrNotExist)`},
		{"existing_errors", "import (\n\t\"errors\"\n\t\"os\"\n)", `os.IsExist(errors.New("x"))`, "import (\n\t\"errors\"\n\t\"os\"\n)", `errors.Is(errors.New("x"), os.ErrExist)`},
		{"fs_unaffected", "import (\n\t\"io/fs\"\n\t\"os\"\n)", `os.IsExist(fs.ErrExist)`, "import (\n\t\"errors\"\n\t\"io/fs\"\n\t\"os\"\n)", `errors.Is(fs.ErrExist, os.ErrExist)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := "package main\n\n" + tc.imports + "\n\nfunc f(err error) bool { return " + tc.call + " }\n"
			after := "package main\n\n" + tc.afterImports + "\n\nfunc f(err error) bool { return " + tc.afterCall + " }\n"
			spec := osCheckSpec()
			test.ExpectDataTable(spec, simplification.OsExistenceChecks, func(t *testing.T, rows []simplification.OsExistenceCheckRow) {
				if len(rows) != 1 || rows[0].Decision != "rewritten" {
					t.Fatalf("impact: %+v", rows)
				}
			})
			spec.RewriteRun(t, test.GoMod("module example.com/test\n\ngo 1.13\n"), test.Golang(before, after).WithAfterRecipe(assertOsCheckAttribution))
		})
	}
}

func TestOsChecksHeldBindings(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"pkg_errors", `package main
import "os"
import "github.com/pkg/errors"
func f() bool { return os.IsNotExist(errors.New("x")) }
`},
		{"blank_errors", `package main
import "os"
import _ "errors"
func f(err error) bool { return os.IsNotExist(err) }
`},
		{"dot_errors", `package main
import "os"
import . "errors"
func f() bool { return os.IsNotExist(New("x")) }
`},
		{"shadow_alias", `package main
import "os"
import e "errors"
var _ = e.New("x")
func f(err error) bool { e := 1; _ = e; return os.IsNotExist(err) }
`},
		{"parameter", `package main
import "os"
func f(err error, errors int) bool { return os.IsExist(err) }
`},
		{"type_parameter", `package main
import "os"
func f[errors any](err error) bool { return os.IsExist(err) }
`},
		{"range", `package main
import "os"
func f(err error) bool { for errors := range []int{1} { _ = errors; if os.IsExist(err) { return true } }; return false }
`},
		{"closure", `package main
import "os"
func f(err error) bool { errors := 1; return func() bool { _ = errors; return os.IsExist(err) }() }
`},
		{"dot_sentinel", `package main
import . "os"
func f(err error) bool { ErrNotExist := err; _ = ErrNotExist; return IsNotExist(err) }
`},
		{"other_dot", `package main
import . "os"
import . "fmt"
func f(err error) bool { Println(err); return IsNotExist(err) }
`},
		{"package_collision", `package main
import "os"
var errors = 1
func f(err error) bool { return os.IsNotExist(err) }
`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec := osCheckSpec()
			test.ExpectDataTable(spec, simplification.OsExistenceChecks, func(t *testing.T, rows []simplification.OsExistenceCheckRow) {
				if len(rows) != 1 || rows[0].Decision != "held" || rows[0].Reason == "" {
					t.Fatalf("impact: %+v", rows)
				}
			})
			spec.RewriteRun(t, test.GoMod("module example.com/test\n\ngo 1.25\n"), test.Golang(tc.src))
		})
	}
}

func TestOsChecksModuleEvidence(t *testing.T) {
	before := "package main\n\nimport \"os\"\n\nfunc f(err error) bool { return os.IsNotExist(err) }\n"
	after := "package main\n\nimport (\n\t\"errors\"\n\t\"os\"\n)\n\nfunc f(err error) bool { return errors.Is(err, os.ErrNotExist) }\n"
	for _, tc := range []struct {
		name, mod string
		change    bool
	}{
		{"unknown", "", false}, {"old", "module example.com/test\n\ngo 1.12\n", false},
		{"floor", "module example.com/test\n\ngo 1.13\n", true},
		{"patch", "module example.com/test\n\ngo 1.13.1\n", true},
		{"implicit", "module example.com/test\n", true},
		{"toolchain_not_minimum", "module example.com/test\n\ngo 1.12\ntoolchain go1.25.0\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := test.Golang(before)
			if tc.change {
				src = test.Golang(before, after)
			}
			var sources []test.Sources
			if tc.mod != "" {
				sources = append(sources, test.GoMod(tc.mod))
			}
			sources = append(sources, src)
			osCheckSpec().RewriteRun(t, sources...)
		})
	}
	t.Run("nested_old", func(t *testing.T) {
		osCheckSpec().RewriteRun(t, test.GoMod("module example.com/root\n\ngo 1.25\n"),
			test.GoMod("module example.com/sub\n\ngo 1.12\n").WithPath("sub/go.mod"),
			test.Golang(before).WithPath("sub/main.go"), test.Golang(before, after).WithPath("submarine/main.go"))
	})
	t.Run("normalized_nested", func(t *testing.T) {
		osCheckSpec().RewriteRun(t, test.GoMod("module example.com/root\n\ngo 1.25\n"),
			test.GoMod("module example.com/sub\n\ngo 1.12\n").WithPath("./sub/../nested/go.mod"),
			test.Golang(before).WithPath("nested/main.go"))
	})
	t.Run("windows_absolute_unknown", func(t *testing.T) {
		osCheckSpec().RewriteRun(t, test.GoMod("module example.com/root\n\ngo 1.25\n"), test.Golang(before).WithPath(`C:\unrelated\main.go`))
	})
	t.Run("cross_file_build_variant", func(t *testing.T) {
		osCheckSpec().RewriteRun(t, test.GoMod("module example.com/test\n\ngo 1.25\n"),
			test.Golang(before).WithPath("main.go"),
			test.Golang("//go:build windows\n\npackage main\n\nvar errors = 1\n").WithPath("other_windows.go"))
	})
}

func TestOsChecksPreserveCommentsAndEvaluation(t *testing.T) {
	osCheckSpec().RewriteRun(t, test.GoMod("module example.com/test\n\ngo 1.13\n"), test.Golang(`package main

import "os"

func next() error { return os.ErrNotExist }
func f() bool {
 return os./* selector */IsNotExist(/* argument */next() /* after */)
}
`, `package main

import (
	"errors"
	"os"
)

func next() error { return os.ErrNotExist }
func f() bool {
 return errors./* selector */Is(/* argument */next() /* after */, os.ErrNotExist)
}
`))
}

func TestOsChecksMultilineArguments(t *testing.T) {
	osCheckSpec().RewriteRun(t, test.GoMod("module example.com/test\n\ngo 1.13\n"), test.Golang(`package main

import "os"

func f(err error) bool {
 return os.IsNotExist(
  err, // trailing
 )
}
`, `package main

import (
	"errors"
	"os"
)

func f(err error) bool {
 return errors.Is(
  err, os.ErrNotExist, // trailing
 )
}
`))
}

// The native command is configurable so the same emitted tree is verified at
// the minimum supported release as well as the current toolchain. No downloads
// or consumer module changes are made by this test.
func TestOsChecksNative(t *testing.T) {
	bins := []string{"go"}
	if configured := os.Getenv("GO_ERRORS_IS_TOOLCHAINS"); configured != "" {
		bins = strings.Split(configured, string(os.PathListSeparator))
	}
	before := `package witness

import "os"

func missing(err error) bool { return os.IsNotExist(err) }
func exists(err error) bool { return os.IsExist(err) }
var evaluations int
func next() error { evaluations++; return os.ErrNotExist }
func evaluate() bool { return os.IsNotExist(next()) }
`
	after := `package witness

import (
	"errors"
	"os"
)

func missing(err error) bool { return errors.Is(err, os.ErrNotExist) }
func exists(err error) bool { return errors.Is(err, os.ErrExist) }
var evaluations int
func next() error { evaluations++; return os.ErrNotExist }
func evaluate() bool { return errors.Is(next(), os.ErrNotExist) }
`
	checks := `package witness
import (
 "errors"
 "fmt"
 "os"
 "syscall"
 "testing"
)
type custom struct { calls *int; target error }
func (c custom) Error() string { return "custom" }
func (c custom) Is(target error) bool { *c.calls++; return target == c.target }
func TestBehavior(t *testing.T) {
 evaluations = 0
 if !evaluate() || evaluations != 1 { t.Fatal("argument must evaluate once") }
 for _, tc := range []struct{ target error; old, got func(error) bool; system error }{
  {os.ErrNotExist, os.IsNotExist, missing, syscall.ENOENT},
  {os.ErrExist, os.IsExist, exists, syscall.EEXIST},
 } {
  for _, err := range []error{nil, errors.New("unrelated"), tc.target, tc.system, &os.PathError{Op:"stat", Path:"x", Err:tc.target}, &os.LinkError{Op:"link", Old:"x", New:"y", Err:tc.system}, &os.SyscallError{Syscall:"open", Err:tc.system}} {
   if tc.got(err) != tc.old(err) { t.Fatalf("direct error %T changed", err) }
  }
  wrapped := fmt.Errorf("context: %w", tc.target)
  if tc.old(wrapped) || tc.got(wrapped) != modern { t.Fatal("wrapped-error behavior") }
  calls := 0
  c := custom{&calls, tc.target}
  if tc.old(c) || calls != 0 { t.Fatal("os predicate invoked custom Is") }
  if tc.got(c) != modern { t.Fatal("custom Is result") }
  want := 0; if modern { want = 1 }; if calls != want { t.Fatalf("custom Is calls %d", calls) }
 }
}
`
	for _, bin := range bins {
		t.Run(filepath.Base(filepath.Dir(filepath.Dir(bin))), func(t *testing.T) {
			for _, modern := range []bool{false, true} {
				src := before
				mode := "false"
				if modern {
					src = after
					mode = "true"
				}
				nativeOsCheck(t, bin, src, checks+"\nconst modern = "+mode+"\n")
			}
		})
	}
	osCheckSpec().RewriteRun(t, test.GoMod("module example.com/witness\n\ngo 1.13\n"), test.Golang(before, after).WithAfterRecipe(func(t *testing.T, cu *golang.CompilationUnit) {
		assertOsCheckAttribution(t, cu)
		for _, bin := range bins {
			nativeOsCheck(t, bin, printer.Print(cu), checks+"\nconst modern = true\n")
		}
	}))
}

func nativeOsCheck(t *testing.T, bin, source, checks string) {
	t.Helper()
	dir := t.TempDir()
	for name, content := range map[string]string{"main.go": source, "witness_test.go": checks} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(bin, "test", "main.go", "witness_test.go")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GO111MODULE=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", bin, err, out)
	}
}

func TestOsChecksConflictAndPartialEvidence(t *testing.T) {
	src := test.Golang(`package main
import "os"
func f(err error) bool { return os.IsNotExist(err) }
`)
	t.Run("partial_attribution", func(t *testing.T) {
		partial := src
		partial.Markers = []java.Marker{golang.PartialTypeAttribution{Reason: "build variant unavailable"}}
		osCheckSpec().RewriteRun(t, test.GoMod("module example.com/test\n\ngo 1.13\n"), partial)
	})
	t.Run("conflicting_source_version", func(t *testing.T) {
		conflict := src
		conflict.Markers = []java.Marker{golang.GoResolutionResult{Path: "go.mod", GoVersion: "1.12"}}
		osCheckSpec().RewriteRun(t, test.GoMod("module example.com/test\n\ngo 1.13\n"), conflict)
	})
	t.Run("conflicting_module_files", func(t *testing.T) {
		osCheckSpec().RewriteRun(t, test.GoMod("module example.com/test\n\ngo 1.13\n"), test.GoMod("module example.com/test\n\ngo 1.12\n").WithPath("./go.mod"), src)
	})
}

func TestOsChecksUnparsedBoundaries(t *testing.T) {
	for _, tc := range []struct{ name, broken string }{
		{"module", "sub/go.mod"}, {"sibling", "sub/broken.go"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gm, err := parser.ParseGoModFile("go.mod", "module example.com/test\n\ngo 1.13\n")
			if err != nil {
				t.Fatal(err)
			}
			cu, err := parser.NewGoParser().Parse("sub/main.go", "package main\nimport \"os\"\nfunc f(err error) bool { return os.IsNotExist(err) }\n")
			if err != nil {
				t.Fatal(err)
			}
			broken := &java.ParseError{SourcePath: tc.broken, Text: "unparsed"}
			r := &simplification.PreferErrorsIsForOsCheck{}
			ctx := recipe.NewExecutionContext()
			acc := r.InitialValue(ctx)
			scan := r.Scanner(acc)
			for _, src := range []java.Tree{gm, broken, cu} {
				scan.Visit(src, ctx)
			}
			edit := r.EditorWithData(acc)
			if actual := edit.Visit(cu, ctx); actual != cu {
				t.Fatal("unparsed boundary must preserve the original tree")
			}
		})
	}
}

func TestOsChecksWindowsModuleBoundary(t *testing.T) {
	// RewriteRun classifies go.mod by Unix path.Base before invoking a recipe;
	// pass parsed LSTs directly to model persisted Windows source paths.
	root, err := parser.ParseGoModFile("go.mod", "module example.com/root\n\ngo 1.25\n")
	if err != nil {
		t.Fatal(err)
	}
	nested, err := parser.ParseGoModFile(`sub\go.mod`, "module example.com/sub\n\ngo 1.12\n")
	if err != nil {
		t.Fatal(err)
	}
	cu, err := parser.NewGoParser().Parse(`sub\main.go`, "package main\nimport \"os\"\nfunc f(err error) bool { return os.IsNotExist(err) }\n")
	if err != nil {
		t.Fatal(err)
	}
	r := &simplification.PreferErrorsIsForOsCheck{}
	ctx := recipe.NewExecutionContext()
	acc := r.InitialValue(ctx)
	scan := r.Scanner(acc)
	for _, src := range []java.Tree{root, nested, cu} {
		scan.Visit(src, ctx)
	}
	if actual := r.EditorWithData(acc).Visit(cu, ctx); actual != cu {
		t.Fatal("Windows module boundary was ignored")
	}
}

func assertOsCheckAttribution(t *testing.T, cu *golang.CompilationUnit) {
	t.Helper()
	fresh, err := parser.NewGoParser().Parse(cu.SourcePath, printer.Print(cu))
	if err != nil {
		t.Fatal(err)
	}
	collect := func(tree java.Tree) []*java.MethodInvocation {
		var calls []*java.MethodInvocation
		visitor.Walk(tree, func(node java.Tree) bool {
			if mi, ok := node.(*java.MethodInvocation); ok && matcher.NewMethodMatcher("errors Is(..)").Matches(mi) {
				calls = append(calls, mi)
			}
			return true
		})
		return calls
	}
	emitted, reparsed := collect(cu), collect(fresh)
	if len(emitted) == 0 || len(emitted) != len(reparsed) {
		t.Fatalf("typed errors.Is calls: emitted=%d reparsed=%d", len(emitted), len(reparsed))
	}
	for i, call := range emitted {
		if !reflect.DeepEqual(call.MethodType, reparsed[i].MethodType) {
			t.Fatal("emitted method signature differs from compiler reparse")
		}
		var sentinel *java.Identifier
		switch arg := call.Arguments.Elements[1].Element.(type) {
		case *java.FieldAccess:
			sentinel = arg.Name.Element
		case *java.Identifier:
			sentinel = arg
		}
		if sentinel == nil || sentinel.FieldType == nil || matcher.GetFullyQualifiedName(sentinel.FieldType.Owner) != "os" || (sentinel.FieldType.Name != "ErrExist" && sentinel.FieldType.Name != "ErrNotExist") {
			t.Fatalf("missing os sentinel attribution: %+v", sentinel)
		}
	}
}

type osCheckChain struct {
	recipe.Base
	steps []recipe.Recipe
}

func (*osCheckChain) Name() string        { return "org.example.OsCheckChain" }
func (*osCheckChain) DisplayName() string { return "Test os modernization chaining" }
func (*osCheckChain) Description() string {
	return "Exercise a typed downstream template without reparsing the emitted tree."
}
func (r *osCheckChain) RecipeList() []recipe.Recipe { return r.steps }

func TestOsChecksRecipeChaining(t *testing.T) {
	err := template.Expr("osCheckError")
	follow := template.NewRecipe(
		template.RecipeName("org.example.OsCheckFollow"),
		template.WithBefore(fmt.Sprintf("errors.Is(%s, os.ErrNotExist)", err), template.Imports("errors", "os")),
		template.WithAfter(fmt.Sprintf("errors.Is(%s, os.ErrExist)", err), template.Imports("errors", "os")),
		template.WithCaptures(err),
	)
	test.NewRecipeSpec().WithRecipe(&osCheckChain{steps: []recipe.Recipe{&simplification.PreferErrorsIsForOsCheck{}, follow}}).RewriteRun(t,
		test.GoMod("module example.com/witness\n\ngo 1.13\n"),
		test.Golang("package witness\n\nimport \"os\"\n\nfunc f(err error) bool { return os.IsNotExist(err) }\n",
			"package witness\n\nimport (\n\t\"errors\"\n\t\"os\"\n)\n\nfunc f(err error) bool { return errors.Is(err, os.ErrExist) }\n"),
	)
}
