/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package simplification_test

import (
	"fmt"
	"github.com/moderneinc/recipes-go/recipes/simplification"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
	"github.com/stretchr/testify/require"
	"testing"
)

type independentMissingDiscardTypes struct{ visitor.GoVisitor }

func (v *independentMissingDiscardTypes) VisitIdentifier(id *java.Identifier, p any) java.J {
	next := *id
	if id.Name == "Discard" || matcher.GetFullyQualifiedName(id.Type) == "io" {
		next.Type = nil
		next.FieldType = nil
	}
	return &next
}

func TestIndependentDiscardPartialAliasHoldsRepository(t *testing.T) {
	read := discardUnit(t, "read.go", `package main;import old "io/ioutil";var sink=old.Discard`)
	for _, source := range []string{
		`package main;import out "io";func f(){out.Discard=nil}`,
		`package main;import out "io";var p=&out.Discard`,
		`package main;import . "io";var p=&Discard`,
	} {
		t.Run(source, func(t *testing.T) {
			partial := discardUnit(t, "partial.go", source)
			partial = visitor.Init(&independentMissingDiscardTypes{}).Visit(partial, nil).(*golang.CompilationUnit)
			before := printer.Print(partial)
			out, _ := discardRun(t, &simplification.PreferIoDiscard{}, read, partial)
			require.Same(t, read, out[0])
			require.Same(t, partial, out[1])
			require.Equal(t, before, printer.Print(partial))
			audited, ctx := discardRun(t, &simplification.AuditDiscardMigration{}, read, partial)
			require.Same(t, read, audited[0])
			require.Same(t, partial, audited[1])
			rows := discardRows(ctx)
			require.Len(t, rows, 2)
			require.False(t, rows[1].ResolvedBinding)
			for _, row := range rows {
				require.False(t, row.Eligible)
				require.Equal(t, "Discard binding is unresolved", row.HoldReason)
				require.Equal(t, "partial.go", row.BlockingSourcePath)
			}
		})
	}
}

func TestIndependentDiscardParallelQualifierIsolation(t *testing.T) {
	r := &simplification.PreferIoDiscard{}
	for i := 0; i < 24; i++ {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			source := `package main;import old "io/ioutil";func f(){_=old.Discard;_=old.Discard}`
			if i%3 == 1 {
				source = `package main;import("io";old "io/ioutil");var w io.Writer;func f(){_=old.Discard;_=old.Discard}`
			}
			if i%3 == 2 {
				source = `package main;import(out "io";old "io/ioutil");var w out.Writer;func f(){_=old.Discard;_=old.Discard}`
			}
			before := discardUnit(t, "main.go", source)
			printed := printer.Print(before)
			types := discardTypes(before)
			out, _ := discardRun(t, r, before)
			after := out[0].(*golang.CompilationUnit)
			require.NotEqual(t, printed, printer.Print(after))
			require.Equal(t, printed, printer.Print(before))
			require.Equal(t, types, discardTypes(before))
			fresh := discardUnit(t, "main.go", printer.Print(after))
			require.Equal(t, discardTypes(fresh), discardTypes(after))
			again, _ := discardRun(t, r, after)
			require.Same(t, after, again[0])
		})
	}
}

func TestIndependentDiscardNative(t *testing.T) {
	for _, c := range []struct {
		name, source, sibling string
		change                bool
	}{
		{"ordinary", `package main;import("fmt";"io/ioutil");func main(){n,e:=ioutil.Discard.Write([]byte("abc"));fmt.Println(n,e)}`, "", true},
		{"aliased", `package main;import("fmt";old "io/ioutil");func main(){n,e:=old.Discard.Write([]byte("abc"));fmt.Println(n,e)}`, "", true},
		{"fresh-name", `package main;import("fmt";"io/ioutil");func main(){io:=1;n,e:=ioutil.Discard.Write([]byte("abc"));fmt.Println(io,n,e)}`, "", true},
		{"sibling-name", `package main;import("fmt";old "io/ioutil");func main(){n,e:=old.Discard.Write([]byte("abc"));fmt.Println(n,e)}`, `package main;var io=1`, true},
		{"modern-write", `package main;import("bytes";"fmt";"io";"io/ioutil");func main(){var b bytes.Buffer;io.Discard=&b;ioutil.Discard.Write([]byte("abc"));fmt.Println(b.String())}`, "", false},
		{"legacy-write", `package main;import("bytes";"fmt";"io";"io/ioutil");func main(){var b bytes.Buffer;ioutil.Discard=&b;io.Discard.Write([]byte("abc"));fmt.Println(b.String())}`, "", false},
		{"address-alias", `package main;import("bytes";"fmt";out "io";old "io/ioutil");func main(){var b bytes.Buffer;p:=&out.Discard;*p=&b;old.Discard.Write([]byte("abc"));fmt.Println(b.String())}`, "", false},
		{"address-equality", `package main;import("fmt";"io";"io/ioutil");func main(){fmt.Println(&io.Discard==&ioutil.Discard)}`, "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			files := map[string]string{"go.mod": "module example.com/review\n\ngo 1.16\n", "main.go": readDirSource(t, c.source)}
			if c.sibling != "" {
				files["sibling.go"] = readDirSource(t, c.sibling)
			}
			before, e := independentNative(t, files)
			require.NoError(t, e, before)
			out := independentRewrite(t, &simplification.PreferIoDiscard{}, files)
			after, e := independentNative(t, out)
			require.NoError(t, e, after)
			require.Equal(t, before, after)
			if c.change {
				require.NotEqual(t, files["main.go"], out["main.go"])
			} else {
				require.Equal(t, files["main.go"], out["main.go"])
			}
		})
	}
}

func TestIndependentDiscardExistingQualifierTypeShadow(t *testing.T) {
	for _, c := range []struct{ name, body string }{
		{"type", `type io struct{};_=io{}`},
		{"grouped-alias", `type(io=int);_=io(1)`},
	} {
		t.Run(c.name, func(t *testing.T) {
			files := map[string]string{"go.mod": "module example.com/review\n\ngo 1.16\n", "main.go": readDirSource(t, `package main;import("fmt";"io";"io/ioutil");var w io.Writer;func main(){`+c.body+`;n,e:=ioutil.Discard.Write([]byte("abc"));fmt.Println(n,e)}`)}
			before, e := independentNative(t, files)
			require.NoError(t, e, before)
			out := independentRewrite(t, &simplification.PreferIoDiscard{}, files)
			after, e := independentNative(t, out)
			require.NoError(t, e, after)
			require.Equal(t, before, after)
		})
	}
}
