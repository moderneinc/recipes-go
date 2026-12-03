/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package mapclear

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/moderneinc/recipes-go/recipes/style"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

type inspection struct {
	visitor.GoVisitor
	loops []*java.ForEachLoop
	ids   []*java.Identifier
	calls []*java.MethodInvocation
}

func (v *inspection) VisitForEachLoop(n *java.ForEachLoop, p any) java.J {
	v.loops = append(v.loops, n)
	return v.GoVisitor.VisitForEachLoop(n, p)
}
func (v *inspection) VisitIdentifier(n *java.Identifier, p any) java.J {
	v.ids = append(v.ids, n)
	return v.GoVisitor.VisitIdentifier(n, p)
}
func (v *inspection) VisitMethodInvocation(n *java.MethodInvocation, p any) java.J {
	v.calls = append(v.calls, n)
	return v.GoVisitor.VisitMethodInvocation(n, p)
}
func inspect(t *testing.T, src string) *inspection {
	t.Helper()
	cu, e := parser.NewGoParser().Parse("probe.go", src)
	if e != nil {
		t.Fatal(e)
	}
	v := &inspection{}
	visitor.Init(v).Visit(cu, nil)
	return v
}

func shape(typ java.JavaType) string {
	switch x := typ.(type) {
	case *java.JavaTypeParameterized:
		a := []string{}
		for _, p := range x.TypeParameters {
			a = append(a, shape(p))
		}
		return java.FQNOf(x.Type) + "[" + strings.Join(a, ",") + "]"
	case *java.JavaTypeArray:
		return "array[" + shape(x.ElemType) + "]"
	case *java.JavaTypeClass:
		return x.FullyQualifiedName
	case *java.JavaTypeGenericTypeVariable:
		return fmt.Sprintf("generic(%s,bounds=%d)", x.Name, len(x.Bounds))
	default:
		return fmt.Sprintf("%T", typ)
	}
}

func TestSDKAttributionBoundary(t *testing.T) {
	for _, c := range []struct{ name, decl, typ, want string }{
		{"string", "", "map[string]int", "map[string,int]"},
		{"float", "", "map[float64]int", "map[float64,int]"},
		{"pointer-erased", "", "map[*float64]int", "map[float64,int]"},
		{"array-length-erased", "", "map[[0]float64]int", "map[array[float64],int]"},
		{"array-nan", "", "map[[1]float64]int", "map[array[float64],int]"},
		{"named-map", "type M map[string]int;", "M", "main.M"},
		{"named-basic", "type K float64;", "map[K]int", "map[main.K,int]"},
		{"alias-map", "type M = map[string]int;", "M", "map[string,int]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			v := inspect(t, "package main;"+c.decl+"func f(m "+c.typ+"){for k:=range m{delete(m,k)}}")
			id := v.loops[0].Control.Iterable.Element.(*java.Identifier)
			got := shape(id.Type)
			if got != c.want {
				t.Fatalf("%s != %s", got, c.want)
			}
			t.Log(got)
		})
	}
	for _, constraint := range []string{"comparable", "~string", "~float64"} {
		v := inspect(t, "package main;func f[K "+constraint+"](m map[K]int){for k:=range m{delete(m,k)}}")
		id := v.loops[0].Control.Iterable.Element.(*java.Identifier)
		got := shape(id.Type)
		if got != "map[generic(K,bounds=0),int]" {
			t.Fatal(got)
		}
		t.Logf("constraint=%s becomes %s", constraint, got)
	}
	for _, op := range []string{":=", "="} {
		prefix := ""
		if op == "=" {
			prefix = "var k int;"
		}
		v := inspect(t, "package main;func f(m map[int]int){"+prefix+"for k"+op+"range m{delete(m,k)}}")
		ma := v.loops[0].Control.Variable.Element.(*golang.MultiAssignment)
		short := java.FindMarker[golang.ShortVarDecl](ma.Markers) != nil
		if short != (op == ":=") {
			t.Fatalf("%s short=%v", op, short)
		}
		key := ma.Variables[0].Element.(*java.Identifier)
		del := v.calls[0]
		arg := del.Arguments.Elements[1].Element.(*java.Identifier)
		if key.FieldType == nil || key.FieldType != arg.FieldType {
			t.Fatal("binding not shared")
		}
		if java.FindMarker[golang.Builtin](del.Markers) == nil {
			t.Fatal("builtin absent")
		}
		t.Logf("%s: short=%v key binding shared=true delete owner=%s", op, short, java.FQNOf(del.MethodType.DeclaringType))
	}
	v := inspect(t, `package main;func f(m map[int]int){delete:=func(map[int]int,int){};for k:=range m{delete(m,k)}}`)
	if java.FindMarker[golang.Builtin](v.calls[0].Markers) != nil {
		t.Fatal("shadow delete marked builtin")
	}
	t.Log("shadow delete lacks Builtin marker")
	v = inspect(t, `package main;func f(){x:=1;_ = x;{x:=2;_ = x}}`)
	var xs []*java.Identifier
	for _, id := range v.ids {
		if id.Name == "x" {
			xs = append(xs, id)
		}
	}
	if len(xs) != 4 {
		t.Fatalf("x count %d", len(xs))
	}
	if xs[0].FieldType != xs[1].FieldType || xs[2].FieldType != xs[3].FieldType || xs[0].FieldType == xs[2].FieldType {
		t.Fatal("unexpected object identity")
	}
	if !reflect.DeepEqual(xs[0].FieldType, xs[2].FieldType) {
		t.Fatal("expected structurally indistinguishable shadow descriptors")
	}
	t.Log("shadow locals have distinct FieldType pointer identities but structurally equal descriptors (same owner/name/type)")
}

// Characterizes the supplied baseline, deliberately not a desired eligibility test.
// Keep this separate when adopting the independent native oracle onto a fixed branch.
func TestSuppliedBaselineRewritesUnsafePatterns(t *testing.T) {
	for _, c := range []struct{ name, setup, loop, want string }{
		{"wrong-map", "func f(m,other map[string]int)", "for k:=range m{delete(other,k)}", "clear(m)"},
		{"wrong-key", "func f(m map[int]int)", "for k:=range m{delete(m,k+1)}", "clear(m)"},
		{"assigned-key", "func f(m map[int]int,k int)", "for k=range m{delete(m,k)}", "clear(m)"},
		{"nan-key", "func f(m map[float64]int)", "for k:=range m{delete(m,k)}", "clear(m)"},
		{"shadow-delete", "func f(m map[int]int,delete func(map[int]int,int))", "for k:=range m{delete(m,k)}", "clear(m)"},
		{"shadow-clear", "func f(m map[int]int,clear func(map[int]int))", "for k:=range m{delete(m,k)}", "clear(m)"},
		{"slice", "func f(m map[int]int,s []int)", "for k:=range s{delete(m,k)}", "clear(s)"},
		{"repeated-call", "func f(get func()map[int]int)", "for k:=range get(){delete(get(),k)}", "clear(get())"},
	} {
		t.Run(c.name, func(t *testing.T) {
			cu, e := parser.NewGoParser().Parse("probe.go", "package main;"+c.setup+"{"+c.loop+"}")
			if e != nil {
				t.Fatal(e)
			}
			out := printer.Print((&style.FindMapRangeClear{}).Editor().Visit(cu, nil))
			if !strings.Contains(out, c.want) {
				t.Fatalf("expected %s in %s", c.want, out)
			}
			t.Log(out)
		})
	}
}

// Parses actual consumer source, invokes the supplied baseline, and compiles/runs
// a tiny test inside that vendored package. No consumer checkout is changed.
func TestBoundedConsumer(t *testing.T) {
	root := os.Getenv("CASEY_FRENO")
	if root == "" {
		t.Skip("set CASEY_FRENO to the synced github/freno checkout")
	}
	path := filepath.Join(root, "vendor/github.com/pmezard/go-difflib/difflib/difflib.go")
	bytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	src := string(bytes)
	cu, err := parser.NewGoParser().Parse(path, src)
	if err != nil {
		t.Fatal(err)
	}
	after := printer.Print((&style.FindMapRangeClear{}).Editor().Visit(cu, nil))
	if !strings.Contains(after, "clear(junk)") || !strings.Contains(after, "clear(popular)") {
		t.Fatal("baseline no longer produces the two wrong-map rewrites")
	}
	probe := `package difflib
import "testing"
func TestCasey(t *testing.T){
 m:=NewMatcherWithJunk([]string{"junk","keep"},[]string{"junk","keep"},false,func(s string)bool{return s=="junk"})
 t.Logf("junk index=%d junk set=%d",len(m.b2j["junk"]),len(m.bJunk))
 b:=make([]string,200);for i:=range b{b[i]="popular"}
 m=NewMatcherWithJunk(nil,b,true,nil)
 t.Logf("popular index=%d popular set=%d",len(m.b2j["popular"]),len(m.bPopular))
}`
	for i, variant := range []string{src, after} {
		dir := t.TempDir()
		for name, data := range map[string]string{"go.mod": "module example.com/consumer\n\ngo 1.26\n", "difflib.go": variant, "casey_test.go": probe} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		cmd := exec.CommandContext(ctx, "go", "test", "-run", "TestCasey", "-v")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off", "GOTOOLCHAIN=local")
		out, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			t.Fatalf("variant %d: %v\n%s", i, err, out)
		}
		wants := []string{"junk index=0 junk set=1", "popular index=0 popular set=1"}
		if i == 1 {
			wants = []string{"junk index=1 junk set=0", "popular index=200 popular set=0"}
		}
		for _, want := range wants {
			if !strings.Contains(string(out), want) {
				t.Fatalf("missing %s in %s", want, out)
			}
		}
		t.Logf("variant %d: %s", i, out)
	}
}
