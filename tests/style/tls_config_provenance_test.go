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

// Exercise the production lifecycle: every source is scanned before the editor
// is resolved or applied, including source files the editor itself excludes.
func editAll(cus ...*golang.CompilationUnit) []*golang.CompilationUnit {
	r := &style.EnforceTlsVerification{}
	ctx := recipe.NewExecutionContext()
	acc := r.InitialValue(ctx)
	scanner := r.Scanner(acc)
	for _, cu := range cus {
		scanner.Visit(cu, ctx)
	}
	editor := r.EditorWithData(acc)
	out := make([]*golang.CompilationUnit, len(cus))
	for i, cu := range cus {
		out[i] = editor.Visit(cu, ctx).(*golang.CompilationUnit)
	}
	return out
}
func edit(cu *golang.CompilationUnit) *golang.CompilationUnit { return editAll(cu)[0] }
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
			if !aok || !bok || !hasUniverseConstantBinding(ia) || !hasUniverseConstantBinding(ib) {
				t.Fatal("rewritten operand lost universe binding")
			}
		}
	}
	if second := edit(out); second != out {
		t.Fatal("second application changed pointer")
	}
	return out
}

func hasUniverseConstantBinding(id *java.Identifier) bool {
	binding := id.FieldType
	return binding != nil && binding.Name == id.Name && matcher.GetFullyQualifiedName(binding.Owner) == "builtin" && binding.FlagsBitMap&25 == 25
}

func TestTlsProvenanceBindingFormsAndHolds(t *testing.T) {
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
					if hasUniverseConstantBinding(id) != universe {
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

func TestTlsProvenanceSourceClassification(t *testing.T) {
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
	builtin, config, oldMarker bool
}

func (v *stripEvidence) VisitIdentifier(id *java.Identifier, p any) java.J {
	id = v.GoVisitor.VisitIdentifier(id, p).(*java.Identifier)
	if v.builtin && id.Name == "true" {
		n := *id
		n.FieldType = nil
		if v.oldMarker {
			n.Markers = java.AddMarker(n.Markers, golang.NewBuiltin())
		}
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
func TestTlsProvenancePartialAttributionHolds(t *testing.T) {
	src := "package fixture\nimport \"crypto/tls\"\nvar config = &tls.Config{InsecureSkipVerify:true}\n"
	for _, mode := range []string{"missing_binding", "missing_config", "missing_both", "legacy_marker_only"} {
		t.Run(mode, func(t *testing.T) {
			cu := parse(t, "config.go", src)
			v := visitor.Init(&stripEvidence{builtin: mode != "missing_config", config: mode == "missing_config" || mode == "missing_both", oldMarker: mode == "legacy_marker_only"})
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
				expected = "dynamic or unresolved"
			}
			attr := "attributed"
			if mode == "missing_config" || mode == "missing_both" {
				attr = "unresolved Config type"
			}
			if rows[0].ValueBinding != expected || rows[0].TypeAttribution != attr {
				t.Fatalf("row %+v", rows[0])
			}
		})
	}
}

func TestTlsProvenanceCrossFileShadow(t *testing.T) {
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
func TestTlsProvenanceSeparateVerifierCounterexamples(t *testing.T) {
	for _, c := range callbackCases {
		t.Run(c.name, func(t *testing.T) {
			src := callbackSource(c.body)
			cu := parse(t, "config.go", src)
			// The unrelated unused factory remains eligible. Only the factory
			// case connects its result to the callback-bearing configuration.
			want := src
			if c.name != "returned" {
				want = strings.Replace(src, "InsecureSkipVerify:true", "InsecureSkipVerify:!true", 1)
			}
			verifyTransformation(t, cu, want)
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
	for name, content := range map[string]string{"go.mod": "module tlsfixture\ngo 1.25.0\n", "config.go": src, "main.go": runtimeControl} {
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
func TestTlsProvenanceNativePinnedCertificateControl(t *testing.T) {
	for _, c := range callbackCases {
		t.Run(c.name, func(t *testing.T) {
			src := callbackSource(c.body)
			out := printer.Print(edit(parse(t, "config.go", src)))
			before, after := runNative(t, src), runNative(t, out)
			t.Logf("native before %s; after %s", before, after)
			if before != "success=true callbackCalls=1 untrusted=false\nrejectSuccess=false rejectCallbackCalls=1" {
				t.Fatal("pinning control failed before recipe")
			}
			want := "success=true callbackCalls=1 untrusted=false\nrejectSuccess=false rejectCallbackCalls=1"
			if after != want {
				t.Fatalf("native after: %s; want %s", after, want)
			}
		})
	}
}

func TestTlsProvenanceNativeShadowedFalseControl(t *testing.T) {
	const false = 1 == 1
	original, old, newValue := true, false, !true
	if !original || !old || newValue {
		t.Fatalf("native values: %t %t %t", original, old, newValue)
	}
	t.Log(fmt.Sprintf("original=%t old replacement=%t recipe replacement=%t", original, old, newValue))
}

func TestTlsProvenanceCrossFileCallbackCounterexample(t *testing.T) {
	files := []parser.FileInput{
		{Path: "config.go", Content: "package fixture\nimport \"crypto/tls\"\nvar cfg = &tls.Config{InsecureSkipVerify:true}\n"},
		{Path: "verify.go", Content: "package fixture\nimport \"crypto/tls\"\nfunc init(){cfg.VerifyConnection=func(tls.ConnectionState)error{return nil}}\n"},
	}
	cus, err := parser.NewGoParser().ParsePackage(files)
	if err != nil {
		t.Fatal(err)
	}
	before := printer.Print(cus[0])
	for _, ordered := range [][]*golang.CompilationUnit{cus, {cus[1], cus[0]}} {
		out := editAll(ordered...)
		for i := range out {
			if out[i] != ordered[i] {
				t.Fatal("cross-file callback failed to hold original pointer")
			}
		}
	}
	if printer.Print(cus[0]) != before {
		t.Fatal("input mutated")
	}
}

func TestTlsProvenanceParseOnlyHolds(t *testing.T) {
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

func TestTlsProvenanceConfigurationFlows(t *testing.T) {
	cases := []struct {
		name, declarations, body string
		change                   bool
	}{
		{"alias_free", "", `cfg:=&tls.Config{InsecureSkipVerify:true}; alias:=cfg; alias.ServerName="host"; return cfg`, true},
		{"value_copy_free", "", `cfg:=tls.Config{InsecureSkipVerify:true}; copy:=cfg; return &copy`, true},
		{"clone_free", "", `cfg:=&tls.Config{InsecureSkipVerify:true}; return cfg.Clone()`, true},
		{"helper_free", `func configure(c *tls.Config){c.ServerName="host"}`, `cfg:=&tls.Config{InsecureSkipVerify:true};configure(cfg);return cfg`, true},
		{"helper_returns", `func configure(c *tls.Config)*tls.Config{c.ServerName="host";return c}`, `cfg:=&tls.Config{InsecureSkipVerify:true};return configure(cfg)`, true},
		{"factory_free", `func base()*tls.Config{return &tls.Config{InsecureSkipVerify:true}}`, `cfg:=base();cfg.ServerName="host";return cfg`, true},
		{"nil_write", "", `cfg:=&tls.Config{InsecureSkipVerify:true};cfg.VerifyConnection=nil;return cfg`, true},
		{"parallel_callback", "", `cfg:=&tls.Config{InsecureSkipVerify:true};cfg.ServerName,cfg.VerifyConnection="host",verify;return cfg`, false},
		{"parallel_alias", "", `cfg:=&tls.Config{InsecureSkipVerify:true};alias,n:=cfg,1;_ = n;alias.VerifyConnection=verify;return cfg`, false},
		{"tuple_callback", `func options()(string,func(tls.ConnectionState)error){return "host",verify}`, `cfg:=&tls.Config{InsecureSkipVerify:true};cfg.ServerName,cfg.VerifyConnection=options();return cfg`, false},
		{"unknown_escape", `var consume func(*tls.Config)`, `cfg:=&tls.Config{InsecureSkipVerify:true};consume(cfg);return cfg`, false},
		{"interface_escape", `var consume func(any)`, `cfg:=&tls.Config{InsecureSkipVerify:true};consume(cfg);return cfg`, false},
		{"container_escape", `var consume func(any)`, `cfg:=&tls.Config{InsecureSkipVerify:true};consume([]*tls.Config{cfg});return cfg`, false},
		{"field_alias", `type holder struct{config *tls.Config}`, `cfg:=&tls.Config{InsecureSkipVerify:true};h:=holder{cfg};h.config.VerifyConnection=verify;return cfg`, false},
		{"pointer_field_alias", `type holder struct{config *tls.Config}`, `cfg:=&tls.Config{InsecureSkipVerify:true};h:=&holder{cfg};h.config.VerifyConnection=verify;return cfg`, false},
		{"map_key_escape", "", `cfg:=&tls.Config{InsecureSkipVerify:true};m:=map[*tls.Config]bool{cfg:true};for c:=range m {c.VerifyConnection=verify};return cfg`, false},
		{"map_key_insertion", "", `cfg:=&tls.Config{InsecureSkipVerify:true};m:=map[*tls.Config]bool{};m[cfg]=true;for c:=range m {c.VerifyConnection=verify};return cfg`, false},
		{"map_value_escape", "", `cfg:=&tls.Config{InsecureSkipVerify:true};m:=map[string]*tls.Config{"c":cfg};m["c"].VerifyConnection=verify;return cfg`, false},
		{"container_index", "", `cfg:=&tls.Config{InsecureSkipVerify:true};configs:=[]*tls.Config{cfg};configs[0].VerifyConnection=verify;return cfg`, false},
		{"factory_named_result", `func base()*tls.Config{return &tls.Config{InsecureSkipVerify:true}};func relay()(c *tls.Config){c=base();return}`, `cfg:=relay();cfg.VerifyConnection=verify;return cfg`, false},
		{"parenthesized_callback", "", `cfg:=&tls.Config{InsecureSkipVerify:true};(cfg.VerifyConnection)=verify;return cfg`, false},
		{"parenthesized_callback_address", "", `cfg:=&tls.Config{InsecureSkipVerify:true};p:=&(cfg.VerifyConnection);*p=verify;return cfg`, false},
		{"unrelated_callback_named_storage", `type holder struct{VerifyConnection *tls.Config}`, `cfg:=&tls.Config{InsecureSkipVerify:true};h:=holder{};h.VerifyConnection=cfg;h.VerifyConnection.VerifyConnection=verify;return cfg`, false},
		{"unrelated_callback_field", `type holder struct{Config *tls.Config;VerifyConnection func(tls.ConnectionState)error}`, `cfg:=&tls.Config{InsecureSkipVerify:true};h:=holder{Config:cfg};h.VerifyConnection=verify;return h.Config`, true},
		{"generic_factory", `func base[T any]()*tls.Config{return &tls.Config{InsecureSkipVerify:true}}`, `cfg:=base[int]();cfg.VerifyConnection=verify;return cfg`, false},
		{"callback_address", "", `cfg:=&tls.Config{InsecureSkipVerify:true};p:=&cfg.VerifyConnection;*p=verify;return cfg`, false},
		{"peer_callback", `imported_placeholder`, `cfg:=&tls.Config{InsecureSkipVerify:true}; cfg.VerifyPeerCertificate=peer;return cfg`, false},
		{"conditional", "", `cfg:=&tls.Config{InsecureSkipVerify:true};if cfg!=nil {cfg.VerifyConnection=verify};return cfg`, false},
		{"named_result", `func base()(c *tls.Config){c=&tls.Config{InsecureSkipVerify:true};return}`, `cfg:=base();cfg.VerifyConnection=verify;return cfg`, false},
		{"factory_value", `func base()*tls.Config{return &tls.Config{InsecureSkipVerify:true}}`, `factory:=base;cfg:=factory();cfg.VerifyConnection=verify;return cfg`, false},
		{"external_factory", `var base func()*tls.Config`, `cfg:=&tls.Config{InsecureSkipVerify:true};cfg=base();return cfg`, false},
		{"callback_before_copy", "", `cfg:=&tls.Config{InsecureSkipVerify:true};cfg.VerifyConnection=verify;copy:=cfg.Clone();return copy`, false},
		{"callback_reset", "", `cfg:=&tls.Config{InsecureSkipVerify:true};cfg.VerifyConnection=verify;cfg.VerifyConnection=nil;return cfg`, false},
		{"channel_escape", "", `cfg:=&tls.Config{InsecureSkipVerify:true};ch:=make(chan *tls.Config,1);ch<-cfg;return cfg`, false},
		{"closure_capture", "", `cfg:=&tls.Config{InsecureSkipVerify:true};func(){cfg.VerifyConnection=verify}();return cfg`, false},
		{"shadowed_name", `func unrelated(){cfg:=&tls.Config{};cfg.VerifyConnection=verify}`, `cfg:=&tls.Config{InsecureSkipVerify:true};return cfg`, true},
		{"scalar_observation", `func observe(s string){}`, `cfg:=&tls.Config{InsecureSkipVerify:true};observe(cfg.ServerName);return cfg`, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			decl := c.declarations
			imports := `import "crypto/tls"`
			if decl == "imported_placeholder" {
				imports = `import("crypto/tls";"crypto/x509")`
				decl = `func peer([][]byte,[][]*x509.Certificate)error{return nil}`
			}
			src := "package fixture\n" + imports + "\nfunc verify(tls.ConnectionState)error{return nil}\n" + decl + "\nfunc config()*tls.Config{" + c.body + "}\n"
			want := src
			if c.change {
				want = strings.ReplaceAll(src, "InsecureSkipVerify:true", "InsecureSkipVerify:!true")
			}
			verifyTransformation(t, parse(t, "config.go", src), want)
		})
	}
}

func TestTlsProvenanceDistinctConfigurations(t *testing.T) {
	src := `package fixture
import "crypto/tls"
func verify(tls.ConnectionState)error{return nil}
func config()*tls.Config{
 cfg:=&tls.Config{InsecureSkipVerify:true}
 {cfg:=&tls.Config{InsecureSkipVerify:true};cfg.VerifyConnection=verify;_ = cfg}
 return cfg
}
`
	want := strings.Replace(src, "InsecureSkipVerify:true", "InsecureSkipVerify:!true", 1)
	verifyTransformation(t, parse(t, "config.go", src), want)
}

func TestTlsProvenanceCrossFileFactoryAndHelper(t *testing.T) {
	for _, callback := range []bool{false, true} {
		t.Run(fmt.Sprint(callback), func(t *testing.T) {
			write := `c.ServerName="host"`
			if callback {
				write = `c.VerifyConnection=func(tls.ConnectionState)error{return nil}`
			}
			files := []parser.FileInput{
				{Path: "base.go", Content: "package fixture\nimport \"crypto/tls\"\nfunc base()*tls.Config{return &tls.Config{InsecureSkipVerify:true}}\n"},
				{Path: "config.go", Content: "package fixture\nimport \"crypto/tls\"\nfunc config()*tls.Config{c:=base();configure(c);return c}\n"},
				{Path: "configure.go", Content: "package fixture\nimport \"crypto/tls\"\nfunc configure(c *tls.Config){" + write + "}\n"},
			}
			cus, err := parser.NewGoParser().ParsePackage(files)
			if err != nil {
				t.Fatal(err)
			}
			for _, order := range [][]*golang.CompilationUnit{cus, {cus[2], cus[1], cus[0]}} {
				out := editAll(order...)
				for i, cu := range order {
					want := printer.Print(cu)
					if !callback {
						want = strings.ReplaceAll(want, "InsecureSkipVerify:true", "InsecureSkipVerify:!true")
					}
					if printer.Print(out[i]) != want {
						t.Fatalf("%s unexpected output: %s", cu.SourcePath, printer.Print(out[i]))
					}
					if want == printer.Print(cu) && out[i] != cu {
						t.Fatal("no-change pointer replaced")
					}
				}
			}
		})
	}
}

func TestTlsProvenanceTlsConsumers(t *testing.T) {
	for _, body := range []string{
		`return tls.Client(nil,&tls.Config{InsecureSkipVerify:true})`,
		`return tls.Server(nil,&tls.Config{InsecureSkipVerify:true})`,
		`c,_:=tls.Dial("tcp","host:443",&tls.Config{InsecureSkipVerify:true});return c`,
		`c,_:=tls.DialWithDialer(nil,"tcp","host:443",&tls.Config{InsecureSkipVerify:true});return c`,
	} {
		t.Run(body, func(t *testing.T) {
			src := "package fixture\nimport \"crypto/tls\"\nfunc connect()*tls.Conn{" + body + "}\n"
			verifyTransformation(t, parse(t, "config.go", src), strings.ReplaceAll(src, "InsecureSkipVerify:true", "InsecureSkipVerify:!true"))
		})
	}
}

type stripConfigBindings struct {
	visitor.GoVisitor
	names                 map[string]bool
	dropType, copyBinding bool
}

func (v *stripConfigBindings) VisitIdentifier(id *java.Identifier, p any) java.J {
	id = v.GoVisitor.VisitIdentifier(id, p).(*java.Identifier)
	if !v.names[id.Name] {
		return id
	}
	n := *id
	if v.copyBinding && id.FieldType != nil {
		b := *id.FieldType
		n.FieldType = &b
	} else {
		n.FieldType = nil
	}
	if v.dropType {
		n.Type = nil
	}
	return &n
}
func TestTlsProvenanceIncompleteVariableBindings(t *testing.T) {
	src := `package fixture
import "crypto/tls"
func config()*tls.Config{cfg:=&tls.Config{InsecureSkipVerify:true};alias:=cfg;alias.VerifyConnection=func(tls.ConnectionState)error{return nil};return cfg}
`
	for _, mode := range []string{"missing_alias_binding", "missing_alias_type_and_binding", "disconnected_binding"} {
		t.Run(mode, func(t *testing.T) {
			cu := parse(t, "config.go", src)
			v := visitor.Init(&stripConfigBindings{names: map[string]bool{"alias": true}, dropType: mode == "missing_alias_type_and_binding", copyBinding: mode == "disconnected_binding"})
			cu = v.Visit(cu, nil).(*golang.CompilationUnit)
			if edit(cu) != cu {
				t.Fatal("incomplete configuration binding was treated as callback-free")
			}
		})
	}
}

func TestTlsProvenanceHoldReasons(t *testing.T) {
	for _, c := range []struct{ name, decl, body, reason string }{
		{"callback", "", `cfg:=&tls.Config{InsecureSkipVerify:true};cfg.VerifyConnection=func(tls.ConnectionState)error{return nil};return cfg`, "custom verification callback assigned"},
		{"unknown_call", `var consume func(*tls.Config)`, `cfg:=&tls.Config{InsecureSkipVerify:true};consume(cfg);return cfg`, "configuration argument escapes"},
		{"exported_factory", `func Exported()*tls.Config{return &tls.Config{InsecureSkipVerify:true}}`, `return Exported()`, "configuration escapes through an exported function"},
		{"method_factory", `type factory struct{};func(factory)base()*tls.Config{return &tls.Config{InsecureSkipVerify:true}}`, `return factory{}.base()`, "method result may escape"},
		{"naked_return", `func base()(c *tls.Config){c=&tls.Config{InsecureSkipVerify:true};return}`, `return base()`, "naked return"},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := "package fixture\nimport \"crypto/tls\"\n" + c.decl + "\nfunc config()*tls.Config{" + c.body + "}\n"
			nativeCheck(t, src)
			cu := parse(t, "config.go", src)
			r := &style.EnforceTlsVerification{}
			ctx := recipe.NewExecutionContext()
			acc := r.InitialValue(ctx)
			if r.Scanner(acc).Visit(cu, ctx) != cu {
				t.Fatal("scan changed pointer")
			}
			if r.EditorWithData(acc).Visit(cu, ctx) != cu {
				t.Fatal("held configuration changed")
			}
			store, ok := ctx.GetMessage(recipe.DataTableStoreKey)
			if !ok {
				t.Fatal("missing provenance hold reason")
			}
			rows := store.(*recipe.InMemoryDataTableStore).GetRows(style.TlsConfigurationHolds.Descriptor().Name, "")
			if len(rows) != 1 {
				t.Fatalf("holds: %+v", rows)
			}
			row := rows[0].(style.TlsConfigurationHoldRow)
			if row.SourcePath != "config.go" || row.ConfigurationID == "" || !strings.Contains(row.Reason, c.reason) {
				t.Fatalf("hold: %+v", row)
			}
		})
	}
}

func TestTlsProvenanceCrossFileExcludedCallback(t *testing.T) {
	for _, callbackPath := range []string{"verify_test.go", "vendor/x/verify.go"} {
		t.Run(callbackPath, func(t *testing.T) {
			files := []parser.FileInput{
				{Path: "config.go", Content: "package fixture\nimport \"crypto/tls\"\nvar cfg=&tls.Config{InsecureSkipVerify:true}\n"},
				{Path: callbackPath, Content: "package fixture\nimport \"crypto/tls\"\nfunc init(){cfg.VerifyConnection=func(tls.ConnectionState)error{return nil}}\n"},
			}
			cus, err := parser.NewGoParser().ParsePackage(files)
			if err != nil {
				t.Fatal(err)
			}
			for i, cu := range editAll(cus...) {
				if cu != cus[i] {
					t.Fatal("excluded source callback was not scanned")
				}
			}
		})
	}
}

func TestTlsProvenanceSeparatePackageIdentities(t *testing.T) {
	source := `package fixture
import "crypto/tls"
var cfg=&tls.Config{InsecureSkipVerify:true}
`
	a, err := parser.NewGoParser().ParsePackage([]parser.FileInput{{Path: "a/config.go", Content: source}})
	if err != nil {
		t.Fatal(err)
	}
	b, err := parser.NewGoParser().ParsePackage([]parser.FileInput{
		{Path: "b/config.go", Content: source},
		{Path: "b/callback.go", Content: "package fixture\nimport \"crypto/tls\"\nfunc init(){cfg.VerifyConnection=func(tls.ConnectionState)error{return nil}}\n"},
	})
	if err != nil {
		t.Fatal(err)
	}
	cus := append(a, b...)
	out := editAll(cus...)
	if printer.Print(out[0]) != strings.Replace(source, ":true", ":!true", 1) {
		t.Fatal("same-spelled variable from another package contaminated the independent config")
	}
	if out[1] != cus[1] || out[2] != cus[2] {
		t.Fatal("cross-file binding identity failed to hold callback config")
	}
}

func TestTlsProvenanceIncompleteAggregateBindings(t *testing.T) {
	src := `package fixture
import "crypto/tls"
type holder struct { config *tls.Config }
func config() *tls.Config {
 cfg := &tls.Config{InsecureSkipVerify: true}
 h := holder{config: cfg}
 h.config.VerifyConnection = func(tls.ConnectionState) error { return nil }
 return cfg
}
`
	nativeCheck(t, src)
	cu := parse(t, "config.go", src)
	if edit(cu) != cu {
		t.Fatal("typed aggregate callback was changed")
	}
	strip := visitor.Init(&stripConfigBindings{names: map[string]bool{"h": true}})
	partial := strip.Visit(cu, nil).(*golang.CompilationUnit)
	if edit(partial) != partial {
		t.Fatal("aggregate with missing binding was treated as callback-free")
	}
}
