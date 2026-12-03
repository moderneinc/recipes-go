/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style_test

import (
	"strings"
	"testing"

	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

func TestTlsRereviewNamedCarrierMapKeys(t *testing.T) {
	for _, tc := range []struct{ name, decl, body string }{
		{"named_empty_interface", `type key interface{}`, `var h key=cfg;m:=map[key]bool{};m[h]=true;for k:=range m{k.(*tls.Config).VerifyConnection=verify};return cfg`},
		{"named_method_interface", `type key interface{Clone()*tls.Config}`, `var h key=cfg;m:=map[key]bool{};m[h]=true;for k:=range m{c:=k.Clone();c.VerifyConnection=verify;return c};return cfg`},
		{"anonymous_method_interface", "", `var h interface{Clone()*tls.Config}=cfg;m:=map[interface{Clone()*tls.Config}]bool{};m[h]=true;for k:=range m{c:=k.Clone();c.VerifyConnection=verify;return c};return cfg`},
		{"named_pointer", `type key *tls.Config`, `h:=key(cfg);m:=map[key]bool{};m[h]=true;for k:=range m{k.VerifyConnection=verify};return cfg`},
		{"named_array", `type key [1]*tls.Config`, `h:=key{cfg};m:=map[key]bool{};m[h]=true;for k:=range m{k[0].VerifyConnection=verify};return cfg`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package fixture\nimport \"crypto/tls\"\nfunc verify(tls.ConnectionState)error{return nil}\n" + tc.decl + "\nfunc config()*tls.Config{cfg:=&tls.Config{InsecureSkipVerify:true};" + tc.body + "}\n"
			nativeCheck(t, src)
			verifyTransformation(t, parse(t, "config.go", src), src)
		})
	}
}

func TestTlsRereviewMissingNamedCarriers(t *testing.T) {
	for _, tc := range []struct{ name, decl, body string }{
		{"named_empty_interface", `type carrier interface{}`, `var h carrier=cfg;h.(*tls.Config).VerifyConnection=verify`},
		{"named_method_interface", `type carrier interface{Clone()*tls.Config}`, `var h carrier=cfg;h.Clone().VerifyConnection=verify`},
		{"named_slice", `type carrier []*tls.Config`, `h:=carrier{cfg};h[0].VerifyConnection=verify`},
		{"named_map", `type carrier map[string]*tls.Config`, `h:=carrier{"c":cfg};h["c"].VerifyConnection=verify`},
		{"named_array", `type carrier [1]*tls.Config`, `h:=carrier{cfg};h[0].VerifyConnection=verify`},
		{"named_pointer", `type carrier *tls.Config`, `h:=carrier(cfg);h.VerifyConnection=verify`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package fixture\nimport \"crypto/tls\"\nfunc verify(tls.ConnectionState)error{return nil}\n" + tc.decl + "\nfunc config()*tls.Config{cfg:=&tls.Config{InsecureSkipVerify:true};" + tc.body + ";return cfg}\n"
			nativeCheck(t, src)
			cu := parse(t, "config.go", src)
			if edit(cu) != cu {
				t.Fatal("fully attributed input failed to hold")
			}
			partial := visitor.Init(&reviewStripCarrier{usesOnly: true}).Visit(cu, nil).(*golang.CompilationUnit)
			if out := edit(partial); out != partial {
				t.Fatalf("missing carrier binding allowed repair:\n%s", printer.Print(out))
			}
		})
	}
}

func TestTlsRereviewPositiveBoundaries(t *testing.T) {
	for _, tc := range []struct{ name, decl, body string }{
		{"map_key_local_storage", "", `cfg:=&tls.Config{InsecureSkipVerify:true};m:=map[*tls.Config]bool{};m[cfg]=true;return cfg`},
		{"map_key_scalar_read", "", `cfg:=&tls.Config{InsecureSkipVerify:true};m:=map[*tls.Config]bool{};m[cfg]=true;if m[cfg]{cfg.ServerName="host"};return cfg`},
		{"scalar_slice_index", "", `cfg:=&tls.Config{InsecureSkipVerify:true};s:=[]*tls.Config{cfg};i:=0;return s[i]`},
		{"unrelated_pointer_declaration", `type holder struct{c *tls.Config};var unrelated *holder`, `return &tls.Config{InsecureSkipVerify:true}`},
		{"unrelated_slice_parameter", `type holder struct{c *tls.Config};func unused(h []holder){}`, `return &tls.Config{InsecureSkipVerify:true}`},
		{"carrier_value_helper", `type holder struct{c *tls.Config};func relay(h holder)*tls.Config{return h.c}`, `cfg:=&tls.Config{InsecureSkipVerify:true};return relay(holder{cfg})`},
		{"carrier_pointer_helper", `type holder struct{c *tls.Config};func relay(h *holder)*tls.Config{return h.c}`, `cfg:=&tls.Config{InsecureSkipVerify:true};return relay(&holder{cfg})`},
		{"carrier_explicit_pointer", `type holder struct{c *tls.Config}`, `cfg:=&tls.Config{InsecureSkipVerify:true};var h *holder=&holder{cfg};return h.c`},
		{"carrier_slice_helper", `type holder struct{c *tls.Config};func relay(h []holder)*tls.Config{return h[0].c}`, `cfg:=&tls.Config{InsecureSkipVerify:true};return relay([]holder{{cfg}})`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package fixture\nimport \"crypto/tls\"\n" + tc.decl + "\nfunc config()*tls.Config{" + tc.body + "}\n"
			nativeCheck(t, src)
			verifyTransformation(t, parse(t, "config.go", src), strings.ReplaceAll(src, "InsecureSkipVerify:true", "InsecureSkipVerify:!true"))
		})
	}
}

func TestTlsRereviewNamedCarrierFields(t *testing.T) {
	for _, tc := range []struct{ name, decl, value, write string }{
		{"slice", `type carrier []*tls.Config`, `carrier{cfg}`, `h.c[0].VerifyConnection=verify`},
		{"array", `type carrier [1]*tls.Config`, `carrier{cfg}`, `h.c[0].VerifyConnection=verify`},
		{"map", `type carrier map[string]*tls.Config`, `carrier{"c":cfg}`, `h.c["c"].VerifyConnection=verify`},
		{"pointer", `type carrier *tls.Config`, `carrier(cfg)`, `h.c.VerifyConnection=verify`},
		{"interface", `type carrier interface{}`, `cfg`, `h.c.(*tls.Config).VerifyConnection=verify`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package fixture\nimport \"crypto/tls\"\n" + tc.decl + "\ntype holder struct{c carrier}\nfunc verify(tls.ConnectionState)error{return nil}\nfunc config()*tls.Config{cfg:=&tls.Config{InsecureSkipVerify:true};h:=holder{c:" + tc.value + "};" + tc.write + ";return cfg}\n"
			nativeCheck(t, src)
			verifyTransformation(t, parse(t, "config.go", src), src)
		})
	}
}

func TestTlsRereviewNativeNamedCarriers(t *testing.T) {
	for _, tc := range []struct {
		name, decl, body string
		partial          bool
	}{
		{"named_interface_map_key", `type key interface{}`, `cfg:=&tls.Config{InsecureSkipVerify:true};var h key=cfg;m:=map[key]bool{};m[h]=true;for k:=range m{k.(*tls.Config).VerifyConnection=verify};return cfg`, false},
		{"named_array_map_key", `type key [1]*tls.Config`, `cfg:=&tls.Config{InsecureSkipVerify:true};h:=key{cfg};m:=map[key]bool{};m[h]=true;for k:=range m{k[0].VerifyConnection=verify};return cfg`, false},
		{"named_field", `type carrier []*tls.Config;type holder struct{c carrier}`, `cfg:=&tls.Config{InsecureSkipVerify:true};h:=holder{c:carrier{cfg}};h.c[0].VerifyConnection=verify;return cfg`, false},
		{"partial_named_slice", `type carrier []*tls.Config`, `cfg:=&tls.Config{InsecureSkipVerify:true};h:=carrier{cfg};h[0].VerifyConnection=verify;return cfg`, true},
		{"partial_method_interface", `type carrier interface{Clone()*tls.Config}`, `cfg:=&tls.Config{InsecureSkipVerify:true};var h carrier=cfg;c:=h.Clone();c.VerifyConnection=verify;return c`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := callbackSource(tc.body) + tc.decl + "\n"
			cu := parse(t, "config.go", src)
			if tc.partial {
				cu = visitor.Init(&reviewStripCarrier{usesOnly: true}).Visit(cu, nil).(*golang.CompilationUnit)
			}
			out := printer.Print(edit(cu))
			before, after := runNative(t, src), runNative(t, out)
			t.Logf("before %s; after %s", before, after)
			want := "success=true callbackCalls=1 untrusted=false\nrejectSuccess=false rejectCallbackCalls=1"
			if before != want {
				t.Fatalf("native fixture failed: %s", before)
			}
			if after != want {
				t.Fatalf("named carrier changed callback behavior: %s", after)
			}
		})
	}
}
