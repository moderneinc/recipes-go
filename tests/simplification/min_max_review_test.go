/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package simplification_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moderneinc/recipes-go/recipes/simplification"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
	"github.com/stretchr/testify/require"
)

func reviewMinMaxNative(t *testing.T, files map[string]string, version string) {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/review\n\ngo "+version+"\n"), 0600))
	for name, src := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(src), 0600))
	}
	cmd := exec.Command("go", "test", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off")
	if tc := os.Getenv("REVIEW_GO_TOOLCHAIN"); tc != "" {
		cmd.Env = append(cmd.Env, "GOTOOLCHAIN="+tc)
	}
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "native Go: %s", out)
}

// A call may be discarded through parentheses or a label, not just a direct block child.
func TestReviewMinMaxDiscardedShapes(t *testing.T) {
	for _, statement := range []string{
		`(math.Min(x, 2))`,
		`((math.Max(x, 2)))`,
		`if (math.Min(x,2)); true {}`,
		`for (math.Min(x,2)); false; (math.Max(x,2)) {}`,
		`switch (math.Min(x,2)); {default:}`,
		`label: math.Min(x,2); if x>0 {goto label}`,
		`switch {default: math.Min(x,2)}`,
		`select {default: math.Min(x,2)}`,
	} {
		t.Run(statement, func(t *testing.T) {
			source := readDirSource(t, `package p;import "math";func f(x float64){`+statement+`}`)
			reviewMinMaxNative(t, map[string]string{"main.go": source}, "1.21")
			cu, err := parser.NewGoParser().Parse("main.go", source)
			require.NoError(t, err)
			audit, auditRows := minMaxApply(t, &simplification.AuditMinMaxMigration{}, cu)
			require.Same(t, cu, audit)
			after, rows := minMaxApply(t, &simplification.PreferMinMaxBuiltin{}, cu)
			require.Equal(t, auditRows, rows)
			require.NotEmpty(t, rows)
			for _, row := range rows {
				require.False(t, row.Eligible, "discarded call must be held: %+v", row)
			}
			require.Same(t, cu, after)
			reviewMinMaxNative(t, map[string]string{"main.go": printer.Print(after)}, "1.21")
		})
	}
}

// Compare transformed code to independently compiled math calls, including both
// operand orders and bit patterns for signed zero and finite values.
func TestReviewMinMaxRuntimeTypesAndComments(t *testing.T) {
	source := readDirSource(t, `package p
import "math"
func low(x float64) float64 { return math.Min(/* lower */ x, /* bound */ 0) }
func high(x float64) float64 { return math.Max(0, x /* upper */) }
func lowReverse(x float64) float64 { return math.Min(0,x) }
func highReverse(x float64) float64 { return math.Max(x,0) }
func integer(i int64,x float64) float64 { return math.Min(float64(i),x) }
func fractional() int { return int(math.Min(1.5,2)) }
func constant() any { return math.Max(1,2) }
func typedConstant() any { const n float64=2; return math.Min(n,3) }
func nonconstant(x float64) any { return math.Max(x,2) }
func nested(x float64) float64 { return math.Min(math.Max(x,0),10) }
func evaluate(next func() float64) float64 { return math.Min(next(),2) }
func switchValue(x float64) bool { switch x {case (math.Min(x,2)): return true}; return false }
func preserveComment(x float64) float64 { return math /* receiver */ . /* selector */ Min(x,2) }
func specials(x,y float64) float64 {return math.Min(x,y)}
func specialsMax(x,y float64) float64 {return math.Max(x,y)}
`)
	witness := `package p
import("math";"testing")
func equal(t *testing.T,a,b float64){t.Helper();if math.IsNaN(a)&&math.IsNaN(b){return};if math.Float64bits(a)!=math.Float64bits(b){t.Fatalf("got %x want %x",math.Float64bits(a),math.Float64bits(b))}}
func TestWitness(t *testing.T){
 for _,x:=range []float64{math.Inf(-1),-2,math.Copysign(0,-1),0,math.SmallestNonzeroFloat64,1,math.MaxFloat64,math.Inf(1),math.NaN()} {
  equal(t,low(x),math.Min(x,0));equal(t,high(x),math.Max(0,x))
  equal(t,lowReverse(x),math.Min(0,x));equal(t,highReverse(x),math.Max(x,0))
  for _,i:=range []int64{-1<<63,-1,0,1,1<<63-1}{equal(t,integer(i,x),math.Min(float64(i),x))}
  equal(t,nested(x),math.Min(math.Max(x,0),10))
  equal(t,preserveComment(x),math.Min(x,2))
  if _,ok:=nonconstant(x).(float64);!ok{t.Fatal("nonconstant lost float64")}
 }
 if _,ok:=constant().(float64);!ok{t.Fatal("constant lost float64")}
 if _,ok:=typedConstant().(float64);!ok{t.Fatal("typed constant lost float64")}
 if fractional()!=1{t.Fatal(fractional())}
 if !switchValue(1)||switchValue(3){t.Fatal("switch case changed")}
 calls:=0; equal(t,evaluate(func()float64{calls++;return 3}),2);if calls!=1{t.Fatal(calls)}
 for _,pair:=range [][2]float64{{math.NaN(),math.Inf(-1)},{math.Inf(-1),math.NaN()},{math.NaN(),math.Inf(1)},{math.Inf(1),math.NaN()}}{
  equal(t,specials(pair[0],pair[1]),math.Min(pair[0],pair[1]));equal(t,specialsMax(pair[0],pair[1]),math.Max(pair[0],pair[1]))
 }
}`
	reviewMinMaxNative(t, map[string]string{"main.go": source, "main_test.go": witness}, "1.21")
	cu, err := parser.NewGoParser().Parse("main.go", source)
	require.NoError(t, err)
	originalTypes := readDirTypes(cu)
	audit, expectedRows := minMaxApply(t, &simplification.AuditMinMaxMigration{}, cu)
	require.Same(t, cu, audit)
	after, rows := minMaxApply(t, &simplification.PreferMinMaxBuiltin{}, cu)
	require.Equal(t, expectedRows, rows)
	changed := 0
	for _, row := range rows {
		if row.Eligible {
			changed++
		}
	}
	require.Equal(t, 9, changed)
	printed := printer.Print(after)
	for _, comment := range []string{"/* lower */", "/* bound */", "/* upper */", "/* receiver */", "/* selector */"} {
		require.Equal(t, 1, strings.Count(printed, comment))
	}
	reviewMinMaxNative(t, map[string]string{"main.go": printed, "main_test.go": witness}, "1.21")
	fresh, err := parser.NewGoParser().Parse("main.go", printed)
	require.NoError(t, err)
	require.Equal(t, readDirTypes(fresh), readDirTypes(after))
	require.Equal(t, source, printer.Print(cu))
	require.Equal(t, originalTypes, readDirTypes(cu))
	again, _ := minMaxApply(t, &simplification.PreferMinMaxBuiltin{}, after)
	require.Same(t, after, again)
}

func TestReviewMinMaxSiblingDeclarations(t *testing.T) {
	for _, declaration := range []string{
		`var min=func(a,b float64)float64{return 99}`,
		`var (min=func(a,b float64)float64{return 99})`,
		`const (min=99)`,
		`type (min float64)`,
		`type min = float64`,
		`func min(a,b float64)float64{return 99}`,
	} {
		t.Run(declaration, func(t *testing.T) {
			source := readDirSource(t, `package p;import "math";func f(x float64)float64{return math.Min(x,2)}`)
			other := "package p;" + declaration
			files := map[string]string{"main.go": source, "other.go": other}
			reviewMinMaxNative(t, files, "1.21")
			cus, err := parser.NewGoParser().ParsePackage([]parser.FileInput{{Path: "main.go", Content: source}, {Path: "other.go", Content: other}})
			require.NoError(t, err)
			after, rows := minMaxApply(t, &simplification.PreferMinMaxBuiltin{}, cus[0], cus[1])
			require.Same(t, cus[0], after)
			require.Len(t, rows, 1)
			require.False(t, rows[0].Eligible)
			require.Equal(t, "builtin name occurs in the file or package", rows[0].HoldReason)
		})
	}
}

func TestReviewMinMaxFileVersions(t *testing.T) {
	for _, c := range []struct {
		version, prefix string
		change          bool
	}{
		{"1.20", "", false}, {"1.21", "", true}, {"1.21.0", "", true},
		{"1.21", "//go:build go1.20\n\n", false},
		{"1.21", "// copyright\n\n//go:build go1.20 && linux\n\n", false},
		{"1.21", "//go:build go1.21 || linux\n\n", false},
		{"1.20", "//go:build go1.21\n\n", false},
		{"1.21", "// +build go1.20\n\n", false},
	} {
		t.Run(c.version+c.prefix, func(t *testing.T) {
			source := c.prefix + "package p\n\nimport \"math\"\n\nfunc f(x float64) float64 { return math.Min(x,2) }\n"
			cu, err := parser.NewGoParser().Parse("main.go", source)
			require.NoError(t, err)
			gm, err := parser.ParseGoModFile("go.mod", "module example.com/review\n\ngo "+c.version+"\n")
			require.NoError(t, err)
			r := &simplification.PreferMinMaxBuiltin{}
			ctx := recipe.NewExecutionContext()
			acc := r.InitialValue(ctx)
			r.Scanner(acc).Visit(gm, ctx)
			r.Scanner(acc).Visit(cu, ctx)
			v := r.EditorWithData(acc)
			after := visitor.DrainAfterVisits(v, v.Visit(cu, ctx), ctx)
			if c.change {
				require.NotSame(t, cu, after)
			} else {
				require.Same(t, cu, after)
			}
			// Legacy +build without go:build is intentionally not gofmt-normalized here.
			reviewMinMaxNative(t, map[string]string{"main.go": printer.Print(after)}, c.version)
		})
	}
}

type reviewMinMaxSignatures struct {
	visitor.GoVisitor
	signatures []string
}

func (v *reviewMinMaxSignatures) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	if strings.EqualFold(mi.Name.Name, "min") || strings.EqualFold(mi.Name.Name, "max") {
		mt := mi.MethodType
		v.signatures = append(v.signatures, fmt.Sprintf("%s flags=%d names=%v defaults=%v annotations=%v throws=%v generics=%v", readDirType(mt), mt.FlagsBitMap, mt.ParameterNames, mt.DefaultValue, mt.Annotations, mt.ThrownExceptions, mt.DeclaredFormalTypeNames))
	}
	return v.GoVisitor.VisitMethodInvocation(mi, p)
}
func TestReviewMinMaxSignatureMetadata(t *testing.T) {
	source := readDirSource(t, `package p;import "math";func f(x float64)float64{return math.Min(math.Max(x,0),2)}`)
	cu, err := parser.NewGoParser().Parse("main.go", source)
	require.NoError(t, err)
	original := &reviewMinMaxSignatures{}
	visitor.Init(original).Visit(cu, nil)
	after, _ := minMaxApply(t, &simplification.PreferMinMaxBuiltin{}, cu)
	fresh, err := parser.NewGoParser().Parse("main.go", printer.Print(after))
	require.NoError(t, err)
	a, b := &reviewMinMaxSignatures{}, &reviewMinMaxSignatures{}
	visitor.Init(a).Visit(after, nil)
	visitor.Init(b).Visit(fresh, nil)
	require.Len(t, a.signatures, 2)
	require.Equal(t, b.signatures, a.signatures)
	unchanged := &reviewMinMaxSignatures{}
	visitor.Init(unchanged).Visit(cu, nil)
	require.Equal(t, original.signatures, unchanged.signatures)
}
