/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style_test

import (
	"strings"
	"testing"

	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// A key inserted after map construction must be treated as escaping storage,
// just like the same key written inside a map composite literal.
func TestTlsIndependentMapKeyInsertion(t *testing.T) {
	for _, tc := range []struct{ name, decl, body string }{
		{"pointer_key", "", `m:=map[*tls.Config]bool{};m[cfg]=true;for c:=range m{c.VerifyConnection=verify}`},
		{"interface_key", "", `m:=map[any]bool{};m[cfg]=true;for key:=range m{key.(*tls.Config).VerifyConnection=verify}`},
		{"aggregate_key", `type key struct{c *tls.Config}`, `m:=map[key]bool{};m[key{cfg}]=true;for k:=range m{k.c.VerifyConnection=verify}`},
		{"parallel_insertion", "", `m:=map[*tls.Config]bool{};n:=0;m[cfg],n=true,1;_ = n;for c:=range m{c.VerifyConnection=verify}`},
		{"factory_key", `func base()*tls.Config{return &tls.Config{InsecureSkipVerify:true}}`, `cfg:=base();m:=map[*tls.Config]bool{};m[cfg]=true;for c:=range m{c.VerifyConnection=verify}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			init := `cfg:=&tls.Config{InsecureSkipVerify:true};`
			if tc.name == "factory_key" {
				init = ""
			}
			src := "package fixture\nimport \"crypto/tls\"\n" + tc.decl + "\nfunc verify(tls.ConnectionState)error{return nil}\nfunc config()*tls.Config{" + init + tc.body + ";return cfg}\n"
			nativeCheck(t, src)
			verifyTransformation(t, parse(t, "config.go", src), src)
		})
	}
}

// Retain expression types and all other attribution. Only variable binding
// edges on the carrier are missing. Losing that proof must not enable a repair.
type reviewStripCarrier struct {
	visitor.GoVisitor
	usesOnly bool
	seen     bool
}

func (v *reviewStripCarrier) VisitIdentifier(id *java.Identifier, p any) java.J {
	id = v.GoVisitor.VisitIdentifier(id, p).(*java.Identifier)
	if id.Name != "h" || id.FieldType == nil {
		return id
	}
	if v.usesOnly && !v.seen {
		v.seen = true
		return id
	}
	n := *id
	n.FieldType = nil
	return &n
}

func TestTlsIndependentAggregateMissingBinding(t *testing.T) {
	for _, tc := range []struct{ name, decl, body string }{
		{"struct", `type holder struct{c *tls.Config}`, `h:=holder{c:cfg};h.c.VerifyConnection=verify`},
		{"struct_pointer", `type holder struct{c *tls.Config}`, `h:=&holder{c:cfg};h.c.VerifyConnection=verify`},
		{"slice", "", `h:=[]*tls.Config{cfg};h[0].VerifyConnection=verify`},
		{"array", "", `h:=[1]*tls.Config{cfg};h[0].VerifyConnection=verify`},
		{"map_value", "", `h:=map[string]*tls.Config{"c":cfg};h["c"].VerifyConnection=verify`},
		{"interface", "", `var h any=cfg;h.(*tls.Config).VerifyConnection=verify`},
	} {
		for _, usesOnly := range []bool{false, true} {
			name := tc.name + "/all_bindings"
			if usesOnly {
				name = tc.name + "/use_bindings"
			}
			t.Run(name, func(t *testing.T) {
				src := "package fixture\nimport \"crypto/tls\"\n" + tc.decl + "\nfunc verify(tls.ConnectionState)error{return nil}\nfunc config()*tls.Config{cfg:=&tls.Config{InsecureSkipVerify:true};" + tc.body + ";return cfg}\n"
				nativeCheck(t, src)
				cu := parse(t, "config.go", src)
				if edit(cu) != cu {
					t.Fatal("fully attributed aggregate failed to hold")
				}
				strip := visitor.Init(&reviewStripCarrier{usesOnly: usesOnly})
				partial := strip.Visit(cu, nil).(*golang.CompilationUnit)
				if printer.Print(partial) != src {
					t.Fatal("attribution stripping changed source")
				}
				if out := edit(partial); out != partial {
					t.Fatalf("missing aggregate binding caused unsafe repair:\n%s", printer.Print(out))
				}
			})
		}
	}
}

func TestTlsIndependentNativeCallbackCompatibility(t *testing.T) {
	for _, tc := range []struct {
		name, decl, body string
		partial          bool
	}{
		{"map_key", "", `cfg:=&tls.Config{InsecureSkipVerify:true};configs:=map[*tls.Config]bool{};configs[cfg]=true;for c:=range configs{c.VerifyConnection=verify};return cfg`, false},
		{"missing_aggregate_binding", `type holder struct{c *tls.Config}`, `cfg:=&tls.Config{InsecureSkipVerify:true};h:=holder{cfg};h.c.VerifyConnection=verify;return cfg`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := callbackSource(tc.body) + tc.decl + "\n"
			cu := parse(t, "config.go", src)
			if tc.partial {
				strip := visitor.Init(&reviewStripCarrier{usesOnly: true})
				cu = strip.Visit(cu, nil).(*golang.CompilationUnit)
			}
			out := printer.Print(edit(cu))
			before, after := runNative(t, src), runNative(t, out)
			t.Logf("before %s; after %s", before, after)
			want := "success=true callbackCalls=1 untrusted=false\nrejectSuccess=false rejectCallbackCalls=1"
			if before != want {
				t.Fatalf("native fixture failed: %s", before)
			}
			if after != want {
				t.Fatalf("recipe changed native TLS callback behavior:\nbefore %s\nafter %s", before, after)
			}
		})
	}
}

func TestTlsIndependentNativePositiveRepair(t *testing.T) {
	src := callbackSource(`cfg:=&tls.Config{InsecureSkipVerify:true};copy:=*cfg;return copy.Clone()`)
	out := printer.Print(edit(parse(t, "config.go", src)))
	before, after := runNative(t, src), runNative(t, out)
	if before != "success=true callbackCalls=0 untrusted=false\nrejectSuccess=true rejectCallbackCalls=0" {
		t.Fatalf("native fixture failed: %s", before)
	}
	if after != "success=false callbackCalls=0 untrusted=true\nrejectSuccess=false rejectCallbackCalls=0" {
		t.Fatalf("did not enable built-in verification through copy/Clone: %s", after)
	}
}

// Each fixture is checked by the native compiler before the scanner sees it.
// Positive cases must still repair; conservative escape cases must preserve bytes
// and pointers. verifyTransformation also compares fresh compiler attribution
// and checks idempotence.
func TestTlsIndependentFlowBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, decl, body string
		repair           bool
	}{
		{"alias_pointer_chain", "", `c:=&tls.Config{InsecureSkipVerify:true};p:=&c;q:=*p;q.ServerName="host";return c`, true},
		{"value_copy_then_clone", "", `c:=tls.Config{InsecureSkipVerify:true};d:=c;return d.Clone()`, true},
		{"helper_returns_alias", `func relay(c *tls.Config)*tls.Config{p:=c;p.ServerName="host";return p}`, `c:=&tls.Config{InsecureSkipVerify:true};return relay(c)`, true},
		{"factory_two_hops", `func base()*tls.Config{return &tls.Config{InsecureSkipVerify:true}};func relay()*tls.Config{return base()}`, `return relay()`, true},
		{"tuple_factory_positive", `func base()(*tls.Config,int){return &tls.Config{InsecureSkipVerify:true},1}`, `c,n:=base();_ = n;return c`, true},
		{"struct_storage_positive", `type holder struct{c *tls.Config}`, `c:=&tls.Config{InsecureSkipVerify:true};h:=holder{};h.c=c;return h.c`, true},
		{"slice_storage_positive", "", `c:=&tls.Config{InsecureSkipVerify:true};s:=[]*tls.Config{nil};s[0]=c;return s[0]`, true},
		{"map_value_storage_positive", "", `c:=&tls.Config{InsecureSkipVerify:true};m:=map[string]*tls.Config{};m["c"]=c;return m["c"]`, true},
		{"assertion_positive", "", `c:=&tls.Config{InsecureSkipVerify:true};var a any=c;return a.(*tls.Config)`, true},
		{"nil_callback_reset_positive", "", `c:=&tls.Config{InsecureSkipVerify:true};d:=c.Clone();d.VerifyConnection=nil;return d`, true},
		{"tls_client_through_alias", "", `c:=&tls.Config{InsecureSkipVerify:true};d:=c;_ = tls.Client(nil,d);return c`, true},
		{"server_name_scalar_unknown_consumer", `var observe func(string)`, `c:=&tls.Config{InsecureSkipVerify:true};observe(c.ServerName);return c`, true},
		{"copy_then_clone_callback", "", `c:=tls.Config{InsecureSkipVerify:true};d:=c;q:=d.Clone();q.VerifyConnection=verify;return q`, false},
		{"factory_tuple_callback", `func base()(*tls.Config,int){return &tls.Config{InsecureSkipVerify:true},1}`, `c,n:=base();_ = n;c.VerifyConnection=verify;return c`, false},
		{"helper_double_pointer", `func install(p **tls.Config){(*p).VerifyConnection=verify}`, `c:=&tls.Config{InsecureSkipVerify:true};install(&c);return c`, false},
		{"struct_storage_callback", `type holder struct{c *tls.Config}`, `c:=&tls.Config{InsecureSkipVerify:true};h:=holder{};h.c=c;h.c.VerifyConnection=verify;return c`, false},
		{"embedded_promoted_callback", `type holder struct{*tls.Config}`, `c:=&tls.Config{InsecureSkipVerify:true};h:=holder{c};h.VerifyConnection=verify;return c`, false},
		{"slice_element_callback", "", `c:=&tls.Config{InsecureSkipVerify:true};s:=[]*tls.Config{nil};s[0]=c;s[0].VerifyConnection=verify;return c`, false},
		{"slice_range_callback", "", `c:=&tls.Config{InsecureSkipVerify:true};s:=[]*tls.Config{c};for _,d:=range s{d.VerifyConnection=verify};return c`, false},
		{"map_value_range_callback", "", `c:=&tls.Config{InsecureSkipVerify:true};m:=map[string]*tls.Config{};m["c"]=c;for _,d:=range m{d.VerifyConnection=verify};return c`, false},
		{"map_key_literal_callback", "", `c:=&tls.Config{InsecureSkipVerify:true};m:=map[*tls.Config]bool{c:true};for d:=range m{d.VerifyConnection=verify};return c`, false},
		{"channel_send_receive", "", `c:=&tls.Config{InsecureSkipVerify:true};ch:=make(chan *tls.Config,1);ch<-c;d:=<-ch;d.VerifyConnection=verify;return c`, false},
		{"closure_return_alias", "", `c:=&tls.Config{InsecureSkipVerify:true};f:=func()*tls.Config{return c};d:=f();d.VerifyConnection=verify;return c`, false},
		{"indirect_installer", `func install(c *tls.Config){c.VerifyConnection=verify}`, `c:=&tls.Config{InsecureSkipVerify:true};f:=install;f(c);return c`, false},
		{"method_expression_clone", "", `c:=&tls.Config{InsecureSkipVerify:true};f:=(*tls.Config).Clone;d:=f(c);d.VerifyConnection=verify;return d`, false},
		{"deferred_installer", `func install(c *tls.Config){c.VerifyConnection=verify}`, `c:=&tls.Config{InsecureSkipVerify:true};defer install(c);return c`, false},
		{"goroutine_installer", `func install(c *tls.Config){c.VerifyConnection=verify}`, `c:=&tls.Config{InsecureSkipVerify:true};go install(c);return c`, false},
		{"callback_address_through_helper", `func install(p *func(tls.ConnectionState)error){*p=verify}`, `c:=&tls.Config{InsecureSkipVerify:true};install(&c.VerifyConnection);return c`, false},
		{"interface_assertion_callback", "", `c:=&tls.Config{InsecureSkipVerify:true};var a any=c;d:=a.(*tls.Config);d.VerifyConnection=verify;return c`, false},
		{"named_result_callback", `func base()(c *tls.Config){c=&tls.Config{InsecureSkipVerify:true};return}`, `c:=base();c.VerifyConnection=verify;return c`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package fixture\nimport \"crypto/tls\"\nfunc verify(tls.ConnectionState)error{return nil}\n" + tc.decl + "\nfunc config()*tls.Config{" + tc.body + "}\n"
			nativeCheck(t, src)
			want := src
			if tc.repair {
				want = strings.ReplaceAll(src, "InsecureSkipVerify:true", "InsecureSkipVerify:!true")
			}
			verifyTransformation(t, parse(t, "config.go", src), want)
		})
	}
}
