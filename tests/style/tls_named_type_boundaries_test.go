/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style_test

import (
	"strings"
	"testing"

	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

func TestTlsNamedMapLiteralKeys(t *testing.T) {
	for _, named := range []bool{false, true} {
		decl, mapType := "", "map[*tls.Config]bool"
		if named {
			decl, mapType = "type configs map[*tls.Config]bool", "configs"
		}
		src := "package fixture\nimport \"crypto/tls\"\n" + decl + "\nfunc verify(tls.ConnectionState)error{return nil}\nfunc config()*tls.Config{cfg:=&tls.Config{InsecureSkipVerify:true};h:=cfg;m:=" + mapType + "{h:true};for k:=range m{k.VerifyConnection=verify};return cfg}\n"
		nativeCheck(t, src)
		cu := parse(t, "config.go", src)
		verifyTransformation(t, cu, src)
		partial := visitor.Init(&reviewStripCarrier{usesOnly: true}).Visit(cu, nil).(*golang.CompilationUnit)
		if out := edit(partial); out != partial {
			t.Fatalf("map key missing binding enabled repair: %s", printer.Print(out))
		}
	}
}

func TestTlsNamedTypesWithoutCallbacks(t *testing.T) {
	for _, tc := range []struct{ name, decl, body string }{
		{"pointer_conversion", "type carrier *tls.Config", "cfg:=&tls.Config{InsecureSkipVerify:true};h:=carrier(cfg);return (*tls.Config)(h)"},
		{"interface_assertion", "type carrier interface{}", "cfg:=&tls.Config{InsecureSkipVerify:true};var h carrier=cfg;return h.(*tls.Config)"},
		{"named_assertion", "type carrier *tls.Config", "cfg:=&tls.Config{InsecureSkipVerify:true};var h any=carrier(cfg);return (*tls.Config)(h.(carrier))"},
		{"named_map", "type configs map[*tls.Config]bool", "cfg:=&tls.Config{InsecureSkipVerify:true};m:=configs{cfg:true};_ = m;return cfg"},
		{"nested_type_names", "type holder struct{c *tls.Config};var unused map[*holder][]chan [2]*holder", "return &tls.Config{InsecureSkipVerify:true}"},
		{"generic_type_names", "type holder[T any] struct{c T};var unused *holder[*tls.Config]", "return &tls.Config{InsecureSkipVerify:true}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package fixture\nimport \"crypto/tls\"\n" + tc.decl + "\nfunc config()*tls.Config{" + tc.body + "}\n"
			nativeCheck(t, src)
			verifyTransformation(t, parse(t, "config.go", src), strings.ReplaceAll(src, "InsecureSkipVerify:true", "InsecureSkipVerify:!true"))
		})
	}
}

func TestTlsDefinedConfigAcrossFiles(t *testing.T) {
	source := `package fixture
import (
 "crypto/tls"
 "crypto/x509"
)
func verify([][]byte,[][]*x509.Certificate)error{return nil}
func config()*tls.Config{
 cfg:=&tls.Config{InsecureSkipVerify:true}
 d:=(*second)(cfg)
 d.VerifyPeerCertificate=verify
 return cfg
}
`
	declaration := "package fixture\nimport \"crypto/tls\"\ntype first tls.Config\ntype second first\n"
	nativeCheck(t, source+"type first tls.Config\ntype second first\n")
	for _, reversed := range []bool{false, true} {
		files := []parser.FileInput{{Path: "config.go", Content: source}, {Path: "types.go", Content: declaration}}
		if reversed {
			files[0], files[1] = files[1], files[0]
		}
		units, err := parser.NewGoParser().ParsePackage(files)
		if err != nil {
			t.Fatal(err)
		}
		out := editAll(units...)
		for i, cu := range units {
			if out[i] != cu || printer.Print(cu) != files[i].Content {
				t.Fatal("cross-file defined callback changed")
			}
		}
	}
}

func TestTlsInterfaceConversionKeepsDistinctRepresentations(t *testing.T) {
	src := `package fixture
import "crypto/tls"
type holder struct{c *tls.Config;VerifyConnection func(tls.ConnectionState)error}
func verify(tls.ConnectionState)error{return nil}
func config()*tls.Config{
 cfg:=&tls.Config{InsecureSkipVerify:true}
 h:=holder{c:cfg}
 x:=any(cfg);y:=any(h);_,_=x,y
 h.VerifyConnection=verify
 return cfg
}
`
	nativeCheck(t, src)
	verifyTransformation(t, parse(t, "config.go", src), strings.ReplaceAll(src, "InsecureSkipVerify:true", "InsecureSkipVerify:!true"))
}

type missingCallbackOwner struct{ visitor.GoVisitor }

func (v *missingCallbackOwner) VisitFieldAccess(f *java.FieldAccess, p any) java.J {
	f = v.GoVisitor.VisitFieldAccess(f, p).(*java.FieldAccess)
	if f.Name.Element.Name != "VerifyConnection" {
		return f
	}
	target, ok := f.Target.(*java.ArrayAccess)
	if !ok {
		return f
	}
	out, name, receiver := *f, *f.Name.Element, *target
	name.FieldType = nil
	receiver.Type = nil
	out.Name.Element = &name
	out.Target = &receiver
	return &out
}

func TestTlsMissingCallbackOwnerHolds(t *testing.T) {
	src := `package fixture
import "crypto/tls"
func verify(tls.ConnectionState)error{return nil}
func config()*tls.Config{
 cfg:=&tls.Config{InsecureSkipVerify:true}
 configs:=[]*tls.Config{cfg}
 configs[0].VerifyConnection=verify
 return cfg
}
`
	nativeCheck(t, src)
	cu := parse(t, "config.go", src)
	partial := visitor.Init(&missingCallbackOwner{}).Visit(cu, nil).(*golang.CompilationUnit)
	if printer.Print(partial) != src {
		t.Fatal("erasing attribution changed source")
	}
	if edit(partial) != partial {
		t.Fatal("missing callback owner attribution permitted repair")
	}
}
