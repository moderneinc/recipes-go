/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package errorhandling_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/moderneinc/recipes-go/recipes/errorhandling"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
)

const errorsAsSimple = `package main

type E struct{}
func (*E) Error() string { return "E" }
func f(err error) {
 if e, ok := err.(*E); ok { _ = e; _ = ok }
}
func main() { f(&E{}) }
`

func errorsAsRows(ctx *recipe.ExecutionContext) []errorhandling.ErrorsAsHeldAssertion {
	value, ok := ctx.GetMessage(recipe.DataTableStoreKey)
	if !ok {
		return nil
	}
	var out []errorhandling.ErrorsAsHeldAssertion
	for _, r := range value.(recipe.DataTableStore).GetRows("org.openrewrite.golang.table.ErrorsAsHeldAssertions", "") {
		out = append(out, r.(errorhandling.ErrorsAsHeldAssertion))
	}
	return out
}

func TestUseErrorsAsModuleEvidence(t *testing.T) {
	for _, tt := range []struct {
		name, module, path, reason string
		extra                      map[string]string
	}{
		{name: "minimum", module: "module witness\ngo 1.13\n"},
		{name: "implicit_116", module: "module witness\n"},
		{name: "old", module: "module witness\ngo 1.12\n", reason: "before 1.13"},
		{name: "unknown", reason: "go.mod is unknown"},
		{name: "not_a_module", module: "go 1.25\n", reason: "malformed"},
		{name: "invalid_module_path", module: "module \"bad path\"\ngo 1.25\n", reason: "malformed"},
		{name: "malformed", module: "module witness\ngo nonsense\n", reason: "malformed"},
		{name: "duplicate_directive", module: "module witness\ngo 1.12\ngo 1.25\n", reason: "malformed"},
		{name: "unsupported_syntax", module: "module witness\ngo 1.25\nnonsense v1.0.0\n", reason: "malformed"},
		{name: "normalized", module: "module witness\ngo 1.13\n", path: "./sub/./main.go"},
		{name: "nested_implicit", module: "module witness\ngo 1.12\n", path: "sub/main.go", extra: map[string]string{"sub/go.mod": "module nested\n"}},
		{name: "nested_old", module: "module witness\ngo 1.25\n", path: "sub/main.go", extra: map[string]string{"sub/go.mod": "module nested\ngo 1.12\n"}, reason: "before 1.13"},
		{name: "nested_malformed", module: "module witness\ngo 1.25\n", path: "sub/main.go", extra: map[string]string{"sub/go.mod": "invalid\n"}, reason: "malformed"},
		{name: "segment_boundary", path: "submarine/main.go", extra: map[string]string{"sub/go.mod": "module nested\ngo 1.25\n"}, reason: "go.mod is unknown"},
		{name: "absolute", module: "module witness\ngo 1.25\n", path: "/main.go", reason: "source paths"},
		{name: "parent", module: "module witness\ngo 1.25\n", path: "sub/../main.go", reason: "source paths"},
		{name: "backslash", module: "module witness\ngo 1.25\n", path: `sub\main.go`, reason: "source paths"},
		{name: "drive", module: "module witness\ngo 1.25\n", path: "C:/main.go", reason: "source paths"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := tt.path
			if p == "" {
				p = "main.go"
			}
			sources := map[string]string{p: errorsAsSimple}
			if tt.module != "" {
				sources["go.mod"] = tt.module
			}
			for p, s := range tt.extra {
				sources[p] = s
			}
			trees, paths := errorsAsParse(t, sources, false)
			ctx := recipe.NewExecutionContext()
			after := errorsAsApply(t, trees, ctx)
			errorsAsApply(t, after, ctx)
			for i, n := range after {
				if paths[i] == p {
					if (printer.Print(n) == sources[p]) != (tt.reason != "") {
						t.Errorf("unexpected output\n%s", printer.Print(n))
					}
				}
			}
			rows := errorsAsRows(ctx)
			if tt.reason == "" {
				if len(rows) != 0 {
					t.Fatalf("successful edit reported held rows: %v", rows)
				}
			} else if len(rows) != 1 || rows[0].SourcePath != p || !strings.Contains(rows[0].Reason, tt.reason) || rows[0].Assertion != "e, ok := err.(*E)" {
				t.Fatalf("held rows: %+v; want %q once", rows, tt.reason)
			}
		})
	}
}

func TestUseErrorsAsConflictingAndUnparsedEvidence(t *testing.T) {
	for _, kind := range []string{"conflicting_module", "parse_error_module", "parse_error_sibling", "conflicting_source", "unknown_module_path"} {
		t.Run(kind, func(t *testing.T) {
			trees, _ := errorsAsParse(t, map[string]string{"main.go": errorsAsSimple, "go.mod": "module witness\ngo 1.25\n"}, false)
			var extra java.Tree
			reason := ""
			switch kind {
			case "conflicting_module":
				extra, _ = parser.ParseGoModFile("./go.mod", "module witness\ngo 1.12\n")
				reason = "conflicting"
			case "parse_error_module":
				extra = java.NewParseError("go.mod", "module witness\ngo 1.25\n", errors.New("failed"))
				reason = "go.mod"
			case "parse_error_sibling":
				extra = java.NewParseError("sibling_windows.go", "package main\n", errors.New("failed"))
				reason = "unparsed"
			case "conflicting_source":
				extra, _ = parser.NewGoParser().Parse("./main.go", errorsAsSimple+"\nvar unrelated = 1\n")
				reason = "conflicting"
			case "unknown_module_path":
				extra, _ = parser.ParseGoModFile("../go.mod", "module witness\ngo 1.25\n")
				reason = "source paths"
			}
			for _, reverse := range []bool{false, true} {
				inputs := append([]java.Tree{}, trees...)
				inputs = append(inputs, extra)
				if reverse {
					for i, j := 0, len(inputs)-1; i < j; i, j = i+1, j-1 {
						inputs[i], inputs[j] = inputs[j], inputs[i]
					}
				}
				ctx := recipe.NewExecutionContext()
				after := errorsAsApply(t, inputs, ctx)
				for i, n := range after {
					if n != inputs[i] {
						t.Fatal("changed with conflicting/unknown evidence")
					}
				}
				rows := errorsAsRows(ctx)
				want := 1
				if kind == "conflicting_source" {
					want = 2
				}
				if len(rows) != want {
					t.Fatalf("rows: %+v", rows)
				}
				for _, r := range rows {
					if !strings.Contains(r.Reason, reason) {
						t.Fatalf("reason: %+v", r)
					}
				}
			}
		})
	}
}

func TestUseErrorsAsPackageAndTypeGuards(t *testing.T) {
	for _, tt := range []struct {
		name, source, sibling, reason string
		parseOnly                     bool
	}{
		{name: "existing_stdlib", source: strings.Replace(errorsAsSimple, "type E", "import \"errors\"\nvar _ = errors.New\ntype E", 1)},
		{name: "explicit_stdlib_alias", source: strings.Replace(errorsAsSimple, "type E", "import errors \"errors\"\nvar _ = errors.New\ntype E", 1)},
		{name: "sibling_build_variant", sibling: "//go:build windows\n\npackage main\nvar errors = 1\n", reason: "qualifier"},
		{name: "sibling_parameter", sibling: "package main\nfunc other(errors string) {}\n", reason: "qualifier"},
		{name: "sibling_type", sibling: "package main\ntype errors struct{}\n", reason: "qualifier"},
		{name: "dot_other", source: strings.Replace(errorsAsSimple, "type E", "import . \"fmt\"\nvar _ = Println\ntype E", 1), reason: "dot import"},
		{name: "target_errors", source: strings.ReplaceAll(strings.ReplaceAll(errorsAsSimple, "e, ok", "errors, ok"), "_ = e;", "_ = errors;"), reason: "qualifier"},
		{name: "unknown_types", parseOnly: true, reason: "unresolved"},
		{name: "generic_non_error", source: `package main
import "fmt"
type I[T any] interface { Get() T }
type C struct{}
func (C) Get() int { return 7 }
func main() { var err I[int] = C{}; if x, ok := err.(C); ok { fmt.Print(x.Get()) } }
`, reason: "unrelated"},
		{name: "generic_error", source: `package main
import "fmt"
type I[T any] interface { Error() string; Get() T }
type C struct{}
func (C) Error() string { return "C" }
func (C) Get() int { return 7 }
func main() { var err I[int] = C{}; if x, ok := err.(C); ok { fmt.Print(x.Get()) } }
`, reason: "unresolved"},
		{name: "known_any", source: strings.Replace(errorsAsSimple, "err error", "err any", 1), reason: "unrelated"},
		{name: "unknown_any", source: strings.Replace(errorsAsSimple, "err error", "err any", 1), parseOnly: true, reason: "unresolved"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			source := tt.source
			if source == "" {
				source = errorsAsSimple
			}
			sources := map[string]string{"main.go": source, "go.mod": "module witness\ngo 1.25\n"}
			if tt.sibling != "" {
				sources["sibling_windows.go"] = tt.sibling
			}
			trees, _ := errorsAsParse(t, sources, tt.parseOnly)
			ctx := recipe.NewExecutionContext()
			after := errorsAsApply(t, trees, ctx)
			errorsAsApply(t, after, ctx)
			changed := false
			for i, n := range after {
				changed = changed || n != trees[i]
			}
			if changed != (tt.reason == "") {
				t.Fatalf("changed %v, reason %s", changed, tt.reason)
			}
			rows := errorsAsRows(ctx)
			if tt.reason == "" || tt.reason == "unrelated" {
				if len(rows) > 0 {
					t.Fatalf("spurious rows: %+v", rows)
				}
			} else if len(rows) != 1 || !strings.Contains(rows[0].Reason, tt.reason) {
				t.Fatalf("held rows: %+v", rows)
			}
		})
	}
}
