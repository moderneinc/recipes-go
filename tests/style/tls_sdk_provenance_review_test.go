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

func TestTlsSdkReviewDefinedConfigConversions(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		repair     bool
	}{
		{"pointer_callback", `cfg:=&tls.Config{InsecureSkipVerify:true};d:=(*localConfig)(cfg);d.VerifyConnection=verify;return (*tls.Config)(d)`, false},
		{"value_callback", `cfg:=tls.Config{InsecureSkipVerify:true};d:=localConfig(cfg);d.VerifyConnection=verify;out:=tls.Config(d);return &out`, false},
		{"pointer_callback_address", `cfg:=&tls.Config{InsecureSkipVerify:true};d:=(*localConfig)(cfg);p:=&d.VerifyConnection;*p=verify;return (*tls.Config)(d)`, false},
		{"pointer_positive", `cfg:=&tls.Config{InsecureSkipVerify:true};d:=(*localConfig)(cfg);d.ServerName="host";return (*tls.Config)(d)`, true},
		{"value_positive", `cfg:=tls.Config{InsecureSkipVerify:true};d:=localConfig(cfg);d.ServerName="host";out:=tls.Config(d);return &out`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package fixture\nimport \"crypto/tls\"\ntype localConfig tls.Config\nfunc verify(tls.ConnectionState)error{return nil}\nfunc config()*tls.Config{" + tc.body + "}\n"
			nativeCheck(t, src)
			want := src
			if tc.repair {
				want = strings.ReplaceAll(src, "InsecureSkipVerify:true", "InsecureSkipVerify:!true")
			}
			verifyTransformation(t, parse(t, "config.go", src), want)
		})
	}
}

type sdkReviewEvidence struct {
	visitor.GoVisitor
	mode string
}

func (v *sdkReviewEvidence) VisitIdentifier(id *java.Identifier, p any) java.J {
	id = v.GoVisitor.VisitIdentifier(id, p).(*java.Identifier)
	if id.Name != "true" && id.Name != "nil" {
		return id
	}
	n := *id
	if id.Name == "true" && id.FieldType != nil {
		b := *id.FieldType
		n.FieldType = &b
		switch v.mode {
		case "no_owner":
			b.Owner = nil
		case "no_public":
			b.FlagsBitMap &^= 1
		case "no_static":
			b.FlagsBitMap &^= 8
		case "no_final":
			b.FlagsBitMap &^= 16
		case "wrong_name":
			b.Name = "false"
		case "legacy_only":
			n.FieldType = nil
			n.Markers = java.AddMarker(n.Markers, golang.NewBuiltin())
		}
	}
	if id.Name == "nil" && v.mode == "nil_no_type" {
		n.Type = nil
	}
	return &n
}
func TestTlsSdkReviewIncompleteUniverseEvidence(t *testing.T) {
	src := "package fixture\nimport \"crypto/tls\"\nfunc config()*tls.Config{return &tls.Config{InsecureSkipVerify:true,VerifyConnection:nil}}\n"
	nativeCheck(t, src)
	verifyTransformation(t, parse(t, "config.go", src), strings.Replace(src, ":true", ":!true", 1))
	for _, mode := range []string{"no_owner", "no_public", "no_static", "no_final", "wrong_name", "legacy_only", "nil_no_type"} {
		t.Run(mode, func(t *testing.T) {
			cu := parse(t, "config.go", src)
			partial := visitor.Init(&sdkReviewEvidence{mode: mode}).Visit(cu, nil).(*golang.CompilationUnit)
			if out := edit(partial); out != partial {
				t.Fatalf("incomplete universe evidence allowed repair: %s", printer.Print(out))
			}
			if printer.Print(partial) != src {
				t.Fatal("partial evidence changed source")
			}
		})
	}
}

func TestTlsSdkReviewBuiltinPackageShadow(t *testing.T) {
	// A package named builtin is not the compiler's universe. Package-scoped
	// lower-case constants do not have the universe's public binding evidence.
	for _, decl := range []string{"const true = 1 == 1", "const true = 1 == 2", "var true = 1 == 1"} {
		t.Run(decl, func(t *testing.T) {
			src := "package builtin\nimport \"crypto/tls\"\n" + decl + "\nfunc config()*tls.Config{return &tls.Config{InsecureSkipVerify:true}}\n"
			nativeCheck(t, src)
			verifyTransformation(t, parse(t, "config.go", src), src)
		})
	}
}

func TestTlsSdkReviewNativeDefinedConfig(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"pointer", `cfg:=&tls.Config{InsecureSkipVerify:true};d:=(*localConfig)(cfg);d.VerifyConnection=verify;return (*tls.Config)(d)`},
		{"value", `cfg:=tls.Config{InsecureSkipVerify:true};d:=localConfig(cfg);d.VerifyConnection=verify;out:=tls.Config(d);return &out`},
		{"callback_address", `cfg:=&tls.Config{InsecureSkipVerify:true};d:=(*localConfig)(cfg);p:=&d.VerifyConnection;*p=verify;return (*tls.Config)(d)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := `package main
import "crypto/tls"
type localConfig tls.Config
var verifier func(tls.ConnectionState) error
func verify(s tls.ConnectionState)error{return verifier(s)}
func config(v func(tls.ConnectionState)error)*tls.Config{verifier=v;return buildConfig()}
func buildConfig()*tls.Config{` + tc.body + "}\n"
			out := printer.Print(edit(parse(t, "config.go", src)))
			t.Logf("rewritten config: %s", out)
			before, after := runNative(t, src), runNative(t, out)
			want := "success=true callbackCalls=1 untrusted=false\nrejectSuccess=false rejectCallbackCalls=1"
			t.Logf("before %s; after %s", before, after)
			if before != want {
				t.Fatalf("native fixture failed: %s", before)
			}
			if after != want {
				t.Fatalf("conversion lost custom verifier behavior: %s", after)
			}
		})
	}
}

func TestTlsSdkReviewMixedUniverseAndShadow(t *testing.T) {
	src := `package fixture
import "crypto/tls"
func first()*tls.Config{return &tls.Config{InsecureSkipVerify:true}}
func shadow()*tls.Config{const true=1==2;return &tls.Config{InsecureSkipVerify:true}}
func last()*tls.Config{return &tls.Config{InsecureSkipVerify:true}}
`
	nativeCheck(t, src)
	want := strings.Replace(src, "InsecureSkipVerify:true", "InsecureSkipVerify:!true", 1)
	i := strings.LastIndex(want, "InsecureSkipVerify:true")
	want = want[:i] + strings.Replace(want[i:], "InsecureSkipVerify:true", "InsecureSkipVerify:!true", 1)
	verifyTransformation(t, parse(t, "config.go", src), want)
}
