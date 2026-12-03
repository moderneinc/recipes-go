/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package errorhandling_test

import (
	"fmt"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moderneinc/recipes-go/recipes/errorhandling"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func TestPreferErrorsIsEOFEqual(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsEOF{})
	spec.RewriteRun(t,
		test.GoMod("module example.com/test\ngo 1.13\n"),
		test.Golang(`
			package main

			import "io"

			func f(err error) bool {
				return err == io.EOF
			}
		`, `
			package main

			import (
				"io"
				"errors"
			)

			func f(err error) bool {
				return errors.Is(err, io.EOF)
			}
		`),
	)
}

func TestPreferErrorsIsEOFNotEqual(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsEOF{})
	spec.RewriteRun(t,
		test.GoMod("module example.com/test\ngo 1.13\n"),
		test.Golang(`
			package main

			import "io"

			func f(err error) bool {
				return err != io.EOF
			}
		`, `
			package main

			import (
				"io"
				"errors"
			)

			func f(err error) bool {
				return !errors.Is(err, io.EOF)
			}
		`),
	)
}

func TestPreferErrorsIsEOFNoChangeNil(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsEOF{})
	spec.RewriteRun(t,
		test.GoMod("module example.com/test\ngo 1.13\n"),
		test.Golang(`
			package main

			func f(err error) bool {
				return err == nil
			}
		`),
	)
}

// Skips a non-error (any) operand.
func TestPreferErrorsIsEOFNoChangeNonError(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsEOF{})
	spec.RewriteRun(t,
		test.GoMod("module example.com/test\ngo 1.13\n"),
		test.Golang(`
			package main

			import "io"

			func f(x any) bool {
				return x == io.EOF
			}
		`),
	)
}

// These are native scheduler witnesses: module evidence is supplied to the
// recipe, never simulated by replacing generated source text.
func TestPreferErrorsIsEOFModuleBoundaries(t *testing.T) {
	const src = "package p\nimport \"io\"\nfunc f(err error) bool { return err == io.EOF }\n"
	for _, tc := range []struct{ name, root, nested, file string }{
		{"old", "module example.com/p\ngo 1.12\n", "", "f.go"},
		{"unknown", "", "", "f.go"},
		{"nestedOld", "module example.com/p\ngo 1.25\n", "module example.com/n\ngo 1.12\n", "nested/f.go"},
		{"foreign", "module example.com/p\ngo 1.25\n", "", "../f.go"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sources := []test.Sources{test.Golang(src).WithPath(tc.file)}
			if tc.root != "" {
				sources = append(sources, test.GoMod(tc.root))
			}
			if tc.nested != "" {
				sources = append(sources, test.GoMod(tc.nested).WithPath("nested/go.mod"))
			}
			test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsEOF{}).RewriteRun(t, sources...)
		})
	}
}

func TestPreferErrorsIsEOFSafetyWitnesses(t *testing.T) {
	for name, src := range map[string]string{
		"lookalike": `package p
func f(err error, io struct{ EOF error }) bool { return err == io.EOF }
`,
		"shadow": `package p
import "io"
func f(err error, errors struct{ Is func(error,error) bool }) bool { return err == io.EOF }
`,
		"aliasErrors": `package p
import ("io"; e "errors")
var _ = e.New
func f(err error) bool { return err == io.EOF }
`,
		"beforeOperator": `package p
import "io"
func f(err error) bool { return err /* before */ == io.EOF }
`,
		"afterOperator": `package p
import "io"
func f(err error) bool { return io.EOF != /* after */ err }
`,
	} {
		t.Run(name, func(t *testing.T) {
			test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsEOF{}).RewriteRun(t,
				test.GoMod("module example.com/p\ngo 1.13\n"), test.Golang(src))
		})
	}
}

// applyErrorsIs runs the real scanning/editor lifecycle over supplied LSTs.
// It also checks tree identity on a second pass, including unrelated files.
func applyErrorsIs(t *testing.T, r recipe.ScanningRecipe, trees ...java.Tree) ([]java.Tree, *recipe.InMemoryDataTableStore) {
	t.Helper()
	ctx := recipe.NewExecutionContext()
	store := recipe.NewInMemoryDataTableStore()
	ctx.PutMessage(recipe.DataTableStoreKey, store)
	run := func(in []java.Tree) []java.Tree {
		acc := r.InitialValue(ctx)
		scan := r.Scanner(acc)
		for _, tree := range in {
			if scan.Visit(tree, ctx) != tree {
				t.Fatal("scanner changed tree")
			}
		}
		out := make([]java.Tree, len(in))
		for i, tree := range in {
			v := r.EditorWithData(acc)
			out[i] = visitor.DrainAfterVisits(v, v.Visit(tree, ctx), ctx)
		}
		return out
	}
	out := run(trees)
	again := run(out)
	for i := range out {
		if out[i] != again[i] {
			t.Fatalf("second pass changed tree %d", i)
		}
	}
	return out, store
}
func errorsIsTrees(t *testing.T, sources map[string]string) []java.Tree {
	t.Helper()
	var trees []java.Tree
	var files []parser.FileInput
	for name, src := range sources {
		if strings.HasSuffix(name, ".go") {
			files = append(files, parser.FileInput{Path: name, Content: src})
		} else {
			gm, err := parser.ParseGoModFile(name, src)
			if err != nil {
				t.Fatal(err)
			}
			trees = append(trees, gm)
		}
	}
	cus, err := parser.NewGoParser().ParsePackage(files)
	if err != nil {
		t.Fatal(err)
	}
	for _, cu := range cus {
		trees = append(trees, cu)
	}
	return trees
}
func TestPreferErrorsIsEOFNativeWrapperPolicy(t *testing.T) {
	src := `package main
import ("io"; "fmt")
type custom struct { count *int }
func (c custom) Error() string {return "failure"}
func (c custom) Is(target error) bool { *c.count++; return target==io.EOF }
func matches(err error) bool {return err == io.EOF}
func main() {n:=0; w:=matches(fmt.Errorf("wrapped: %w",io.EOF));c:=matches(custom{&n});fmt.Printf("%v %v %d",w,c,n)}
`
	trees := errorsIsTrees(t, map[string]string{"go.mod": "module example.com/p\ngo 1.13\n", "main.go": src})
	out, _ := applyErrorsIs(t, &errorhandling.PreferErrorsIsEOF{}, trees...)
	native := func(source string) string {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("go", "run", "main.go")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off", "GO111MODULE=off")
		b, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("native run: %v\n%s", err, b)
		}
		return string(b)
	}
	if got := native(src); got != "false false 0" {
		t.Fatal(got)
	}
	for _, tree := range out {
		if _, ok := tree.(*golang.CompilationUnit); ok {
			if got := native(printer.Print(tree)); got != "true true 1" {
				t.Fatal(got)
			}
		}
	}
}

func TestPreferErrorsIsEOFAdditionalModuleEvidence(t *testing.T) {
	const src = "package p\nimport \"io\"\nfunc f(err error) bool {return err == io.EOF}\n"
	for _, tc := range []struct {
		name, modPath, mod, file string
		change                   bool
	}{
		{"minimum", "go.mod", "module example.com/p\ngo 1.13\n", "f.go", true},
		{"implicit116", "go.mod", "module example.com/p\n", "f.go", true},
		{"normalized", "./go.mod", "module example.com/p\ngo 1.13\n", "./sub/../f.go", true},
		{"windowsRelative", "sub\\go.mod", "module example.com/p\ngo 1.13\n", "sub\\f.go", true},
		{"foreignModule", "other/go.mod", "module example.com/p\ngo 1.25\n", "f.go", false},
		{"absolute", "/repo/go.mod", "module example.com/p\ngo 1.25\n", "/repo/f.go", false},
		{"drive", "C:/repo/go.mod", "module example.com/p\ngo 1.25\n", "C:/repo/f.go", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			trees := errorsIsTrees(t, map[string]string{tc.modPath: tc.mod, tc.file: src})
			out, _ := applyErrorsIs(t, &errorhandling.PreferErrorsIsEOF{}, trees...)
			changed := false
			for i := range out {
				changed = changed || out[i] != trees[i]
			}
			if changed != tc.change {
				t.Fatalf("changed=%v, expected %v", changed, tc.change)
			}
		})
	}
}

func TestPreferErrorsIsEOFParseBoundariesAndIncompleteSiblings(t *testing.T) {
	const src = "package p\nimport \"io\"\nfunc f(err error) bool {return err == io.EOF}\n"
	for _, name := range []string{"brokenModule", "nestedBrokenModule", "brokenSibling", "missingPackage", "conflictingModule", "missingFieldType", "missingOwner", "missingQualifierType", "missingMemberType", "missingIdentifierType"} {
		t.Run(name, func(t *testing.T) {
			file := "f.go"
			if name == "nestedBrokenModule" {
				file = "nested/f.go"
			}
			trees := errorsIsTrees(t, map[string]string{"go.mod": "module example.com/p\ngo 1.13\n", file: src})
			switch name {
			case "brokenModule":
				trees[0] = java.NewParseError("go.mod", "broken", fmt.Errorf("broken"))
			case "nestedBrokenModule":
				trees = append(trees, java.NewParseError("nested/go.mod", "broken", fmt.Errorf("broken")))
			case "brokenSibling":
				trees = append(trees, java.NewParseError("sibling_windows.go", "broken", fmt.Errorf("broken")))
			case "missingPackage":
				trees = append(trees, &golang.CompilationUnit{SourcePath: "sibling.go"})
			case "conflictingModule":
				gm, err := parser.ParseGoModFile("./go.mod", "module example.com/p\ngo 1.12\n")
				if err != nil {
					t.Fatal(err)
				}
				trees = append(trees, gm)
			default:
				v := visitor.Init(&errorsIsAttributionDamage{damage: name})
				for i, tree := range trees {
					trees[i] = v.Visit(tree, nil)
				}
			}
			out, _ := applyErrorsIs(t, &errorhandling.PreferErrorsIsEOF{}, trees...)
			for i := range out {
				if out[i] != trees[i] {
					t.Fatalf("changed source %d", i)
				}
			}
		})
	}
}

type errorsIsAttributionDamage struct {
	visitor.GoVisitor
	damage string
}

func (v *errorsIsAttributionDamage) VisitIdentifier(id *java.Identifier, p any) java.J {
	c := *id
	if id.Name == "EOF" {
		switch v.damage {
		case "missingFieldType":
			c.FieldType = nil
		case "missingIdentifierType":
			c.Type = nil
		case "missingMemberType":
			if c.FieldType != nil {
				ft := *c.FieldType
				ft.Type = nil
				c.FieldType = &ft
			}
		case "missingOwner":
			if c.FieldType != nil {
				ft := *c.FieldType
				ft.Owner = nil
				c.FieldType = &ft
			}
		}
	}
	if id.Name == "io" && v.damage == "missingQualifierType" {
		c.Type = nil
	}
	return &c
}

func TestPreferErrorsIsEOFSiblingAndBuildVariantBindings(t *testing.T) {
	const src = "package p\nimport \"io\"\nfunc f(err error) bool {return err == io.EOF}\n"
	for _, sibling := range []string{
		"package p\nvar errors = 1\n",
		"//go:build windows\n\npackage p\nvar errors = 1\n",
		"package p\nfunc unrelated(errors int) {}\n",
	} {
		trees := errorsIsTrees(t, map[string]string{"go.mod": "module example.com/p\ngo 1.13\n", "f.go": src, "sibling_windows.go": sibling})
		out, _ := applyErrorsIs(t, &errorhandling.PreferErrorsIsEOF{}, trees...)
		for i := range out {
			if out[i] != trees[i] {
				t.Fatal("binding collision changed a source")
			}
		}
	}
}

func TestPreferErrorsIsEOFProvenAliasesAndAudit(t *testing.T) {
	src := `package p
import stream "io"
func f(err error) bool {return err == stream.EOF}
`
	test.NewRecipeSpec().WithRecipe(&errorhandling.PreferErrorsIsEOF{}).RewriteRun(t,
		test.GoMod("module example.com/p\ngo 1.13\n"), test.Golang(src, `package p
import (
	stream "io"
	"errors"
)
func f(err error) bool {return errors.Is(err, stream.EOF)}
`))
	for _, tc := range []struct{ source, mod, reason string }{
		{src, "module example.com/p\ngo 1.12\n", "requires Go 1.12"},
		{src, "", "no known owning"},
		{strings.Replace(src, "err ==", "err /*operand*/ ==", 1), "module example.com/p\ngo 1.13\n", "comments"},
		{strings.Replace(src, "err error", "err error, errors int", 1), "module example.com/p\ngo 1.13\n", "shadowed"},
		{"package p\nfunc f(io struct{EOF error},err error) bool {return err==io.EOF}\n", "module example.com/p\ngo 1.13\n", "identity"},
	} {
		sources := map[string]string{"f.go": tc.source}
		if tc.mod != "" {
			sources["go.mod"] = tc.mod
		}
		trees := errorsIsTrees(t, sources)
		_, store := applyErrorsIs(t, &errorhandling.PreferErrorsIsEOF{}, trees...)
		rows := store.GetRows(errorhandling.ErrorsIsHeldComparisons.Descriptor().Name, "")
		if len(rows) == 0 {
			t.Fatalf("missing audit: %s", tc.reason)
		}
		row := rows[0].(errorhandling.ErrorsIsHeldComparison)
		if row.SourcePath != "f.go" || row.Comparison == "" || !strings.Contains(row.Reason, tc.reason) {
			t.Fatalf("unexpected audit: %+v", row)
		}
	}
}

func TestPreferErrorsIsEOFNestedNewOverridesOld(t *testing.T) {
	src := "package p\nimport \"io\"\nfunc f(err error) bool {return err == io.EOF}\n"
	trees := errorsIsTrees(t, map[string]string{"go.mod": "module example.com/p\ngo 1.12\n", "nested/go.mod": "module example.com/n\ngo 1.13\n", "nested/f.go": src})
	out, _ := applyErrorsIs(t, &errorhandling.PreferErrorsIsEOF{}, trees...)
	changed := 0
	for i := range out {
		if out[i] != trees[i] {
			changed++
		}
	}
	if changed != 1 {
		t.Fatalf("changed %d sources", changed)
	}
}

func TestPreferErrorsIsFamilySharedGate(t *testing.T) {
	for _, tc := range []struct {
		r             recipe.ScanningRecipe
		pkg, sentinel string
	}{
		{&errorhandling.PreferErrorsIsEOF{}, "io", "io.EOF"},
		{&errorhandling.PreferErrorsIsSqlNoRows{}, "database/sql", "sql.ErrNoRows"},
		{&errorhandling.PreferErrorsIsContext{}, "context", "context.Canceled"},
		{&errorhandling.PreferErrorsIsContext{}, "context", "context.DeadlineExceeded"},
		{&errorhandling.PreferErrorsIsNetClosed{}, "net", "net.ErrClosed"},
		{&errorhandling.PreferErrorsIsHttpServerClosed{}, "net/http", "http.ErrServerClosed"},
		{&errorhandling.PreferErrorsIsOsInvalid{}, "os", "os.ErrInvalid"},
		{&errorhandling.PreferErrorsIsForFieldAccess{}, "io", "io.EOF"},
		{&errorhandling.PreferErrorsIsOverEquality{}, "io", "io.EOF"},
	} {
		t.Run(tc.r.Name()+tc.sentinel, func(t *testing.T) {
			src := fmt.Sprintf("package p\nimport %q\nfunc f(err error) bool {return err == %s}\n", tc.pkg, tc.sentinel)
			for _, mod := range []string{"", "module example.com/p\ngo 1.12\n"} {
				sources := map[string]string{"f.go": src}
				if mod != "" {
					sources["go.mod"] = mod
				}
				trees := errorsIsTrees(t, sources)
				out, store := applyErrorsIs(t, tc.r, trees...)
				for i := range out {
					if out[i] != trees[i] {
						t.Fatal("unsupported module changed")
					}
				}
				if len(store.GetRows(errorhandling.ErrorsIsHeldComparisons.Descriptor().Name, "")) == 0 {
					t.Fatal("missing held row")
				}
			}
		})
	}
}
