/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package errorhandling_test

import (
	"strings"
	"testing"

	"github.com/moderneinc/recipes-go/recipes/errorhandling"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

// An error interface, including one guarded by err != nil, is not proof of
// immutable text or absence of Formatter/Error callbacks.
func TestSimplifyRedundantErrorWrap(t *testing.T) {
	errorWrapSpec().RewriteRun(t,
		test.GoMod("module example.com/app\n\ngo 1.25\n"),
		test.Golang(`package main
import "fmt"
func f(err error) error { return fmt.Errorf("%w", err) }
func guarded(err error) error { if err != nil { return fmt.Errorf("%w", err) }; return nil }
`))
}

func TestSimplifyRedundantErrorWrapConstructors(t *testing.T) {
	for _, tc := range []struct{ name, imports, expression, result string }{
		{"new", `import ("fmt"; "errors")`, `fmt.Errorf("%w", errors.New(message()))`, `errors.New(message())`},
		{"nested", `import "fmt"`, `fmt.Errorf("%w", fmt.Errorf("value: %s", message()))`, `fmt.Errorf("value: %s", message())`},
		{"aliases", `import (f "fmt"; e "errors")`, `f.Errorf("%w", e.New(message()))`, `e.New(message())`},
		{"dot", `import (. "fmt"; "errors")`, `Errorf("%w", errors.New(message()))`, `errors.New(message())`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := "package main\n" + tc.imports + "\nfunc message() string { return \"failure\" }\nfunc work() error { return " + tc.expression + " }\n"
			after := strings.Replace(before, tc.expression, tc.result, 1)
			// Keep imports independently used to make alias and dot resolution visible.
			before += "var _ = " + map[string]string{"new": "fmt.Sprint", "nested": "fmt.Sprint", "aliases": "f.Sprint", "dot": "Sprint"}[tc.name] + "\n"
			after += "var _ = " + map[string]string{"new": "fmt.Sprint", "nested": "fmt.Sprint", "aliases": "f.Sprint", "dot": "Sprint"}[tc.name] + "\n"
			errorWrapSpec().RewriteRun(t,
				test.GoMod("module example.com/app\n\ngo 1.13\n"), test.Golang(before, after))
		})
	}
}

func TestSimplifyRedundantErrorWrapHeldContexts(t *testing.T) {
	for _, body := range []string{
		`fmt.Errorf("%w", errors.New("x"))`,
		`go fmt.Errorf("%w", errors.New("x"))`,
		`defer fmt.Errorf("%w", errors.New("x"))`,
		`e := fmt.Errorf("%w", errors.New("x")); _ = e`,
	} {
		t.Run(body, func(t *testing.T) {
			errorWrapSpec().RewriteRun(t,
				test.GoMod("module example.com/app\n\ngo 1.25\n"),
				test.Golang("package main\nimport (\"fmt\"; \"errors\")\nfunc f() { "+body+" }\n"))
		})
	}
}

func TestSimplifyRedundantErrorWrapMinimum(t *testing.T) {
	src := "package main\nimport (\"fmt\"; \"errors\")\nfunc f() error { return fmt.Errorf(\"%w\", errors.New(\"x\")) }\nvar _ = fmt.Sprint\n"
	for _, tc := range []struct {
		name, mod string
		change    bool
	}{
		{"old", "module example.com/app\ngo 1.12\n", false},
		{"unknown", "", false},
		{"omitted", "module example.com/app\n", true},
		{"supported", "module example.com/app\ngo 1.13\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := []test.Sources{}
			if tc.mod != "" {
				args = append(args, test.GoMod(tc.mod))
			}
			if tc.change {
				args = append(args, test.Golang(src, strings.Replace(src, `fmt.Errorf("%w", errors.New("x"))`, `errors.New("x")`, 1)))
			} else {
				args = append(args, test.Golang(src))
			}
			errorWrapSpec().RewriteRun(t, args...)
		})
	}
}

func TestSimplifyRedundantErrorWrapNoChangeWithContext(t *testing.T) {
	spec := errorWrapSpec()
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "fmt"

			func f(err error) error {
				return fmt.Errorf("failed to open: %w", err)
			}
		`),
	)
}

// Skips a non-error (any) argument.
func TestSimplifyRedundantErrorWrapNoChangeNonError(t *testing.T) {
	spec := errorWrapSpec()
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "fmt"

			func f(x any) error {
				return fmt.Errorf("%w", x)
			}
		`),
	)
}

func errorWrapSpec() *test.RecipeSpec {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.SimplifyRedundantErrorWrap{})
	// The audit's context-local de-duplication intentionally survives recipe cycles.
	spec.CheckExecutionContextUnchanged = false
	return spec
}

func TestSimplifyRedundantErrorWrapCommentsAndImports(t *testing.T) {
	errorWrapSpec().RewriteRun(t,
		test.GoMod("module example.com/app\ngo 1.13\n"),
		test.Golang(`package main
import (
 "errors"
 "fmt"
)
func f() error {
 return /*call*/ fmt.Errorf(/*format*/ "%w" /*format-end*/, /*operand*/ errors.New(/*message*/ "x") /*end*/)
}
`, `package main
import (
 "errors"
)
func f() error {
 return /*call*/ /*format*/ /*format-end*//*operand*/ errors.New(/*message*/ "x" /*end*/)
}
`))
}

func TestSimplifyRedundantErrorWrapLineComments(t *testing.T) {
	// Moving a line comment across return would insert a semicolon. Hold it.
	errorWrapSpec().RewriteRun(t, test.GoMod("module example.com/app\ngo 1.25\n"), test.Golang(`package main
import ("fmt"; "errors")
func f() error { return fmt.Errorf("%w", // operand
 errors.New("x")) }
`))
}

func TestSimplifyRedundantErrorWrapMultilineComments(t *testing.T) {
	errorWrapSpec().RewriteRun(t, test.GoMod("module example.com/app\ngo 1.25\n"), test.Golang(`package main
import ("fmt"; "errors")
func f() error { return fmt.Errorf(/* a
 b */ "%w", errors.New("x")) }
`))
}

func TestSimplifyRedundantErrorWrapDiscardedInterface(t *testing.T) {
	errorWrapSpec().RewriteRun(t, test.GoMod("module example.com/app\ngo 1.25\n"), test.Golang(`package main
import "fmt"
func f(err error) {
 fmt.Errorf("%w", err)
 go fmt.Errorf("%w", err)
 defer fmt.Errorf("%w", err)
}
`))
}

func TestSimplifyRedundantErrorWrapTrailingCommaComments(t *testing.T) {
	for _, expression := range []string{
		"fmt.Errorf(\"%w\", errors.New(\"x\"), // outer\n)",
		`fmt.Errorf("%w", errors.New("x"), /* outer */)`,
		`fmt.Errorf("%w", errors.New("x", /* inner */) /* outer */)`,
		"fmt.Errorf(\"%w\", errors.New(\"x\", // inner\n) /* outer */)",
	} {
		t.Run(expression, func(t *testing.T) {
			errorWrapSpec().RewriteRun(t,
				test.GoMod("module example.com/app\ngo 1.13\n"),
				test.Golang("package main\nimport (\"fmt\"; \"errors\")\nfunc f() error { return "+expression+" }\n"))
		})
	}
}

func TestSimplifyRedundantErrorWrapCommentedImports(t *testing.T) {
	for _, imports := range []string{
		"import \"errors\"\nimport /* before */ \"fmt\" // after\n",
		"import (\n \"errors\"\n /* before */ \"fmt\" // after\n)\n",
		"import (\n /* before */ \"fmt\" // after\n \"errors\"\n)\n",
		"import (\n \"errors\"\n //nolint:depguard\n \"fmt\"\n)\n",
	} {
		t.Run(imports, func(t *testing.T) {
			errorWrapSpec().RewriteRun(t,
				test.GoMod("module example.com/app\ngo 1.13\n"),
				test.Golang("package main\n"+imports+"func f() error { return fmt.Errorf(\"%w\", errors.New(\"x\")) }\n"))
		})
	}
}

func TestSimplifyRedundantErrorWrapImportLayouts(t *testing.T) {
	for _, tc := range []struct{ name, imports, call string }{
		{"first separate import", "import \"fmt\"\nimport \"errors\"", "fmt.Errorf"},
		{"first aliased import", "import f \"fmt\"\nimport \"errors\"", "f.Errorf"},
		{"second grouped import", "import \"fmt\"\nimport (\"errors\")", "fmt.Errorf"},
		{"boundary comment", "import \"fmt\" // after\nimport \"errors\"", "fmt.Errorf"},
		{"dot import", "import (. \"fmt\"; \"errors\")", "Errorf"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			errorWrapSpec().RewriteRun(t,
				test.GoMod("module example.com/app\ngo 1.13\n"),
				test.Golang("package main\n"+tc.imports+"\nfunc work() error { return "+tc.call+"(\"%w\", errors.New(\"x\")) }\n"))
		})
	}
}

func TestSimplifyRedundantErrorWrapAmbiguousImports(t *testing.T) {
	for _, tc := range []struct{ imports, call, retained string }{
		{"import ()\nimport \"fmt\"\nimport \"errors\"", "fmt.Errorf", ""},
		{"import f \"fmt\"\nimport g \"fmt\"\nimport \"errors\"", "f.Errorf", "var _ = g.Sprint\n"},
		{"import (. \"fmt\"; f \"fmt\"; \"errors\")", "Errorf", "var _ = f.Sprint\n"},
	} {
		t.Run(tc.imports, func(t *testing.T) {
			errorWrapSpec().RewriteRun(t, test.GoMod("module example.com/app\ngo 1.13\n"),
				test.Golang("package main\n"+tc.imports+"\nfunc work() error { return "+tc.call+"(\"%w\", errors.New(\"x\")) }\n"+tc.retained))
		})
	}
}

func TestSimplifyRedundantErrorWrapLocalImportShadow(t *testing.T) {
	errorWrapSpec().RewriteRun(t, test.GoMod("module example.com/app\ngo 1.13\n"), test.Golang(`package main
import ("fmt"; "errors")
func work() error {
 { fmt := struct{ Println func() }{func(){}}; fmt.Println() }
 return fmt.Errorf("%w", errors.New("x"))
}
`))
}
