/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package reviewtls_test

import (
	"fmt"
	"go/ast"
	"go/importer"
	goparser "go/parser"
	"go/token"
	"go/types"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/moderneinc/recipes-go/recipes/style"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

func parse(t *testing.T, path, src string) *golang.CompilationUnit {
	t.Helper()
	cu, err := parser.NewGoParser().Parse(path, src)
	if err != nil {
		t.Fatal(err)
	}
	if printer.Print(cu) != src {
		t.Fatal("input failed round trip")
	}
	return cu
}
func edit(cu *golang.CompilationUnit) *golang.CompilationUnit {
	return (&style.EnforceTlsVerification{}).Editor().Visit(cu, recipe.NewExecutionContext()).(*golang.CompilationUnit)
}
func audit(t *testing.T, cu *golang.CompilationUnit) []style.TlsVerificationRow {
	t.Helper()
	ctx := recipe.NewExecutionContext()
	out := (&style.AuditTlsVerification{}).Editor().Visit(cu, ctx)
	if out != cu {
		t.Fatal("audit changed input pointer")
	}
	v, ok := ctx.GetMessage(recipe.DataTableStoreKey)
	if !ok {
		return nil
	}
	var rows []style.TlsVerificationRow
	for _, row := range v.(*recipe.InMemoryDataTableStore).GetRows(style.TlsVerificationTable.Descriptor().Name, "") {
		rows = append(rows, row.(style.TlsVerificationRow))
	}
	return rows
}
func nativeCheck(t *testing.T, src string) *types.Info {
	t.Helper()
	fset := token.NewFileSet()
	f, err := goparser.ParseFile(fset, "fixture.go", src, goparser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{}}
	conf := types.Config{Importer: importer.Default()}
	if _, err = conf.Check("fixture", fset, []*ast.File{f}, info); err != nil {
		t.Fatal(err)
	}
	return info
}

type fields struct {
	visitor.GoVisitor
	values []java.Expression
}

func (v *fields) VisitKeyValue(k *golang.KeyValue, p any) java.J {
	if id, ok := k.Key.(*java.Identifier); ok && id.Name == "InsecureSkipVerify" {
		v.values = append(v.values, k.Value.Element)
	}
	return v.GoVisitor.VisitKeyValue(k, p)
}
func values(cu *golang.CompilationUnit) []java.Expression {
	v := visitor.Init(&fields{})
	v.Visit(cu, nil)
	return v.values
}
func verifyTransformation(t *testing.T, cu *golang.CompilationUnit, want string) *golang.CompilationUnit {
	t.Helper()
	original := printer.Print(cu)
	oldValues := values(cu)
	oldTypes := make([]java.JavaType, len(oldValues))
	for i, v := range oldValues {
		oldTypes[i] = matcher.TypeOfExpression(v)
	}
	out := edit(cu)
	if printer.Print(cu) != original || !reflect.DeepEqual(values(cu), oldValues) {
		t.Fatal("input mutated")
	}
	for i, v := range oldValues {
		if !reflect.DeepEqual(oldTypes[i], matcher.TypeOfExpression(v)) {
			t.Fatal("input attribution mutated")
		}
	}
	if got := printer.Print(out); got != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", got, want)
	}
	if want == original && out != cu {
		t.Fatal("hold replaced original pointer")
	}
	if want != original && out == cu {
		t.Fatal("change retained original pointer")
	}
	nativeCheck(t, want)
	fresh := parse(t, cu.SourcePath, want)
	a, b := values(out), values(fresh)
	if len(a) != len(b) {
		t.Fatal("fresh field count differs")
	}
	for i := range a {
		if !matcher.IsSameGoType(matcher.TypeOfExpression(a[i]), matcher.TypeOfExpression(b[i])) {
			t.Errorf("field %d fresh compiler type differs: %T %v / %T %v", i, matcher.TypeOfExpression(a[i]), matcher.TypeOfExpression(a[i]), matcher.TypeOfExpression(b[i]), matcher.TypeOfExpression(b[i]))
		}
		ua, oka := a[i].(*java.Unary)
		ub, okb := b[i].(*java.Unary)
		if oka != okb {
			t.Fatal("fresh node kind differs")
		}
		if oka {
			ia, aok := ua.Operand.(*java.Identifier)
			ib, bok := ub.Operand.(*java.Identifier)
			if !aok || !bok || java.FindMarker[golang.Builtin](ia.Markers) == nil || java.FindMarker[golang.Builtin](ib.Markers) == nil {
				t.Fatal("rewritten operand lost universe binding")
			}
		}
	}
	if second := edit(out); second != out {
		t.Fatal("second application changed pointer")
	}
	return out
}

func TestMorganBindingFormsAndHolds(t *testing.T) {
	cases := []struct {
		name, decl, body, binding string
		change                    bool
	}{
		{"universe", "", "return &tls.Config{InsecureSkipVerify: true}", "predeclared true", true},
		{"shadow_false", "const false = 1 == 1", "return &tls.Config{InsecureSkipVerify: true}", "predeclared true", true},
		{"shadow_const_false", "const true = 1 == 2", "return &tls.Config{InsecureSkipVerify: true}", "user binding", false},
		{"shadow_const_true", "const true = 1 == 1", "return &tls.Config{InsecureSkipVerify: true}", "user binding", false},
		{"shadow_var", "var true = 1 == 1", "return &tls.Config{InsecureSkipVerify: true}", "user binding", false},
		{"local_shadow", "", "true := 1 == 1; return &tls.Config{InsecureSkipVerify: true}", "user binding", false},
		{"parameter_shadow", "", "return func(true bool) *tls.Config{return &tls.Config{InsecureSkipVerify:true}}(false)", "user binding", false},
		{"const_alias", "const skip = true", "return &tls.Config{InsecureSkipVerify: skip}", "user binding", false},
		{"dynamic", "var skip bool", "return &tls.Config{InsecureSkipVerify: skip}", "user binding", false},
		{"false", "", "return &tls.Config{InsecureSkipVerify: false}", "predeclared false", false},
		{"paren", "", "return &tls.Config{InsecureSkipVerify: (true)}", "dynamic or unresolved", false},
		{"expression", "", "return &tls.Config{InsecureSkipVerify: 1 == 1}", "dynamic or unresolved", false},
		{"call", "func skip() bool {return true}", "return &tls.Config{InsecureSkipVerify: skip()}", "dynamic or unresolved", false},
		{"nil_callback", "", "return &tls.Config{InsecureSkipVerify: true, VerifyConnection:nil}", "predeclared true", true},
		{"paren_nil_callback", "", "return &tls.Config{InsecureSkipVerify: true, VerifyConnection:(nil)}", "predeclared true", false},
		{"shadow_nil_callback", "var nil func(tls.ConnectionState) error", "return &tls.Config{InsecureSkipVerify: true, VerifyConnection:nil}", "predeclared true", false},
		{"named_callback", "func verify(tls.ConnectionState) error {return nil}", "return &tls.Config{InsecureSkipVerify: true, VerifyConnection:verify}", "predeclared true", false},
		{"comments", "", "return &tls.Config{ /* field */ InsecureSkipVerify: /* reason */ true /* trailing */ }", "predeclared true", true},
		{"type_alias", "type C = tls.Config", "return &C{InsecureSkipVerify: true}", "predeclared true", true},
		{"pointer_elision", "", "return ([]*tls.Config{{InsecureSkipVerify:true}})[0]", "predeclared true", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := "package fixture\nimport \"crypto/tls\"\n" + c.decl + "\nfunc config() *tls.Config {" + c.body + "}\n"
			info := nativeCheck(t, src)
			cu := parse(t, "config.go", src)
			rows := audit(t, cu)
			if len(rows) != 1 || rows[0].ValueBinding != c.binding {
				t.Fatalf("audit: %+v", rows)
			}
			// Compare retained boolean binding with native compiler object identity.
			for _, v := range values(cu) {
				if id, ok := v.(*java.Identifier); ok && (id.Name == "true" || id.Name == "false") {
					universe := false
					for ident, obj := range info.Uses {
						if ident.Name == id.Name && obj == types.Universe.Lookup(id.Name) {
							universe = true
						}
					}
					if (java.FindMarker[golang.Builtin](id.Markers) != nil) != universe {
						t.Fatal("native universe binding mismatch")
					}
				}
			}
			want := src
			if c.change {
				idx := strings.LastIndex(want, "true")
				want = want[:idx] + "!" + want[idx:]
			}
			verifyTransformation(t, cu, want)
		})
	}
}

func TestMorganSourceClassification(t *testing.T) {
	src := "package fixture\nimport \"crypto/tls\"\nvar config = &tls.Config{InsecureSkipVerify:true}\n"
	for _, path := range []string{"config_test.go", "integration/helper.go", "vendor/x/config.go", "nested/vendor/x/config.go", `nested\vendor\x\config.go`, "vendorish/config.go"} {
		t.Run(path, func(t *testing.T) {
			cu := parse(t, path, src)
			rows := audit(t, cu)
			if len(rows) != 1 {
				t.Fatalf("rows %+v", rows)
			}
			vendor := strings.Contains(strings.ReplaceAll("/"+path, `\`, "/"), "/vendor/")
			test := strings.HasSuffix(path, "_test.go")
			role := "production"
			if test {
				role = "test"
			}
			kind := "repository source"
			if vendor {
				kind = "vendored dependency"
			}
			if rows[0].Role != role || rows[0].SourceKind != kind {
				t.Fatalf("classification %+v", rows[0])
			}
			want := src
			if !vendor && !test {
				want = strings.Replace(src, ":true", ":!true", 1)
			}
			verifyTransformation(t, cu, want)
		})
	}
}

type stripEvidence struct {
	visitor.GoVisitor
	builtin, config bool
}

func (v *stripEvidence) VisitIdentifier(id *java.Identifier, p any) java.J {
	id = v.GoVisitor.VisitIdentifier(id, p).(*java.Identifier)
	if v.builtin && id.Name == "true" {
		n := *id
		n.Markers = java.EmptyMarkers
		return &n
	}
	return id
}
func (v *stripEvidence) VisitComposite(c *golang.Composite, p any) java.J {
	c = v.GoVisitor.VisitComposite(c, p).(*golang.Composite)
	if v.config {
		n := *c
		n.Type = nil
		return &n
	}
	return c
}
func TestMorganPartialAttributionHolds(t *testing.T) {
	src := "package fixture\nimport \"crypto/tls\"\nvar config = &tls.Config{InsecureSkipVerify:true}\n"
	for _, mode := range []string{"missing_binding", "missing_config", "missing_both"} {
		t.Run(mode, func(t *testing.T) {
			cu := parse(t, "config.go", src)
			v := visitor.Init(&stripEvidence{builtin: mode != "missing_config", config: mode != "missing_binding"})
			cu = v.Visit(cu, nil).(*golang.CompilationUnit)
			if edit(cu) != cu {
				t.Fatal("partial evidence did not hold")
			}
			rows := audit(t, cu)
			if len(rows) != 1 {
				t.Fatalf("lost review row: %+v", rows)
			}
			expected := "predeclared true"
			if mode != "missing_config" {
				expected = "user binding"
			}
			attr := "attributed"
			if mode != "missing_binding" {
				attr = "unresolved Config type"
			}
			if rows[0].ValueBinding != expected || rows[0].TypeAttribution != attr {
				t.Fatalf("row %+v", rows[0])
			}
		})
	}
}

func TestMorganCrossFileShadow(t *testing.T) {
	files := []parser.FileInput{{Path: "binding.go", Content: "package fixture\nconst true = 1 == 2\n"}, {Path: "config.go", Content: "package fixture\nimport \"crypto/tls\"\nvar c = &tls.Config{InsecureSkipVerify:true}\n"}}
	cus, err := parser.NewGoParser().ParsePackage(files)
	if err != nil {
		t.Fatal(err)
	}
	if edit(cus[1]) != cus[1] {
		t.Fatal("cross-file shadow changed")
	}
	rows := audit(t, cus[1])
	if len(rows) != 1 || rows[0].ValueBinding != "user binding" {
		t.Fatalf("rows %+v", rows)
	}
}

func TestMorganAssignmentCoverage(t *testing.T) {
	for _, c := range []struct {
		name, body string
		observed   int
	}{
		{"simple", "cfg.InsecureSkipVerify = true", 1},
		{"pointer_alias", "alias := cfg; alias.InsecureSkipVerify = true", 1},
		{"parallel", "cfg.InsecureSkipVerify, cfg.ServerName = true, \"example.com\"", 0},
		{"tuple_return", "cfg.InsecureSkipVerify, cfg.ServerName = options()", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := "package fixture\nimport \"crypto/tls\"\nfunc options()(bool,string){return true,\"example.com\"}\nfunc f(cfg *tls.Config){" + c.body + "}\n"
			nativeCheck(t, src)
			cu := parse(t, "config.go", src)
			if edit(cu) != cu {
				t.Fatal("assignment rewritten")
			}
			rows := audit(t, cu)
			t.Logf("audit rows %d: %+v", len(rows), rows)
			if len(rows) != c.observed {
				t.Fatalf("unexpected exact-head behavior: %+v", rows)
			}
			if os.Getenv("TLS_REVIEW_CONTRACT") == "1" && len(rows) != 1 {
				t.Fatal("documented assignment inventory omits this setting")
			}
		})
	}
}

var callbackCases = []struct{ name, body string }{
	{"direct", `cfg := &tls.Config{InsecureSkipVerify:true}; cfg.VerifyConnection=verify; return cfg`},
	{"alias", `cfg := &tls.Config{InsecureSkipVerify:true}; alias := cfg; alias.VerifyConnection=verify; return cfg`},
	{"value_copy", `cfg := tls.Config{InsecureSkipVerify:true}; copy := cfg; copy.VerifyConnection=verify; return &copy`},
	{"clone", `cfg := &tls.Config{InsecureSkipVerify:true}; copy := cfg.Clone(); copy.VerifyConnection=verify; return copy`},
	{"helper", `cfg := &tls.Config{InsecureSkipVerify:true}; install(cfg,verify); return cfg`},
	{"returned", `cfg := base(); cfg.VerifyConnection=verify; return cfg`},
	{"inline_control", `return &tls.Config{InsecureSkipVerify:true,VerifyConnection:verify}`},
}

func callbackSource(body string) string {
	return `package main
import "crypto/tls"
func base() *tls.Config {return &tls.Config{InsecureSkipVerify:true}}
func install(cfg *tls.Config,verify func(tls.ConnectionState) error){cfg.VerifyConnection=verify}
func config(verify func(tls.ConnectionState) error) *tls.Config {` + body + `}
`
}
func TestMorganSeparateVerifierCounterexamples(t *testing.T) {
	for _, c := range callbackCases {
		t.Run(c.name, func(t *testing.T) {
			src := callbackSource(c.body)
			cu := parse(t, "config.go", src)
			want := strings.ReplaceAll(src, "InsecureSkipVerify:true", "InsecureSkipVerify:!true")
			if c.name == "inline_control" {
				want = strings.Replace(want, "InsecureSkipVerify:!true,VerifyConnection:verify", "InsecureSkipVerify:true,VerifyConnection:verify", 1)
			}
			out := verifyTransformation(t, cu, want)
			t.Logf("exact-head emitted: %s", printer.Print(out))
			if os.Getenv("TLS_REVIEW_CONTRACT") == "1" && c.name != "inline_control" && printer.Print(out) != src {
				t.Error("custom verifier configuration was rewritten despite documented hold")
			}
		})
	}
}

const runtimeControl = `package main
import (
 "bytes"
 "crypto/tls"
 "crypto/x509"
 "errors"
 "fmt"
 "io"
 "log"
 "net/http"
 "net/http/httptest"
)
func main(){
 server:=httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.WriteHeader(204)}))
 server.Config.ErrorLog=log.New(io.Discard,"",0)
 server.StartTLS();defer server.Close()
 calls:=0
 // This verifier checks the leaf against an out-of-band trusted exact certificate.
 verify:=func(state tls.ConnectionState) error {calls++;if len(state.PeerCertificates)!=1||!bytes.Equal(state.PeerCertificates[0].Raw,server.Certificate().Raw){return fmt.Errorf("pin mismatch")};return nil}
 transport:=&http.Transport{TLSClientConfig:config(verify)};defer transport.CloseIdleConnections()
 response,err:=(&http.Client{Transport:transport}).Get(server.URL)
 if err==nil {response.Body.Close()}
 var untrusted x509.UnknownAuthorityError
 fmt.Printf("success=%t callbackCalls=%d untrusted=%t\n",err==nil,calls,errors.As(err,&untrusted))
 rejectedCalls:=0
 rejected:=&http.Transport{TLSClientConfig:config(func(tls.ConnectionState) error {rejectedCalls++;return fmt.Errorf("pin mismatch")})};defer rejected.CloseIdleConnections()
 response,err=(&http.Client{Transport:rejected}).Get(server.URL)
 if response!=nil {response.Body.Close()}
 fmt.Printf("rejectSuccess=%t rejectCallbackCalls=%d\n",err==nil,rejectedCalls)
}
`

func runNative(t *testing.T, src string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range map[string]string{"go.mod": "module reviewfixture\ngo 1.25.0\n", "config.go": src, "main.go": runtimeControl} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("go", "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("native run: %v\n%s", err, out)
	}
	return strings.TrimSpace(string(out))
}
func TestMorganNativePinnedCertificateControl(t *testing.T) {
	if os.Getenv("TLS_REVIEW_NATIVE") != "1" {
		t.Skip("set TLS_REVIEW_NATIVE=1 to compile and execute local TLS controls")
	}
	for _, c := range callbackCases {
		t.Run(c.name, func(t *testing.T) {
			src := callbackSource(c.body)
			out := printer.Print(edit(parse(t, "config.go", src)))
			before, after := runNative(t, src), runNative(t, out)
			t.Logf("native before %s; after %s", before, after)
			if before != "success=true callbackCalls=1 untrusted=false\nrejectSuccess=false rejectCallbackCalls=1" {
				t.Fatal("pinning control failed before recipe")
			}
			want := "success=false callbackCalls=0 untrusted=true\nrejectSuccess=false rejectCallbackCalls=0"
			if c.name == "inline_control" {
				want = "success=true callbackCalls=1 untrusted=false\nrejectSuccess=false rejectCallbackCalls=1"
			}
			if after != want {
				t.Fatalf("native after: %s; want %s", after, want)
			}
		})
	}
}

func TestMorganNativeShadowedFalseControl(t *testing.T) {
	const false = 1 == 1
	original, old, newValue := true, false, !true
	if !original || !old || newValue {
		t.Fatalf("native values: %t %t %t", original, old, newValue)
	}
	t.Log(fmt.Sprintf("original=%t old replacement=%t recipe replacement=%t", original, old, newValue))
}

func TestMorganCrossFileCallbackCounterexample(t *testing.T) {
	files := []parser.FileInput{
		{Path: "config.go", Content: "package fixture\nimport \"crypto/tls\"\nvar cfg = &tls.Config{InsecureSkipVerify:true}\n"},
		{Path: "verify.go", Content: "package fixture\nimport \"crypto/tls\"\nfunc init(){cfg.VerifyConnection=func(tls.ConnectionState)error{return nil}}\n"},
	}
	cus, err := parser.NewGoParser().ParsePackage(files)
	if err != nil {
		t.Fatal(err)
	}
	before := printer.Print(cus[0])
	out := edit(cus[0])
	if printer.Print(out) != strings.Replace(before, ":true", ":!true", 1) {
		t.Fatal("exact-head witness changed")
	}
	if printer.Print(cus[0]) != before {
		t.Fatal("input mutated")
	}
	if os.Getenv("TLS_REVIEW_CONTRACT") == "1" && out != cus[0] {
		t.Error("separately declared callback did not hold despite whole-package attribution")
	}
}

func TestMorganParseOnlyHolds(t *testing.T) {
	p := parser.NewGoParser()
	p.ParseOnly = true
	cu, err := p.Parse("config.go", "package fixture\nimport \"crypto/tls\"\nvar cfg = &tls.Config{InsecureSkipVerify:true}\n")
	if err != nil {
		t.Fatal(err)
	}
	if edit(cu) != cu {
		t.Fatal("parse-only tree rewritten")
	}
	if rows := audit(t, cu); len(rows) != 0 {
		t.Fatalf("claimed attribution for parse-only tree: %+v", rows)
	}
}
