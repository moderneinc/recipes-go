/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package simplification_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/simplification"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/stretchr/testify/require"
)

func TestIndependentDiscardSiblingDeclarationKinds(t *testing.T) {
	for _, c := range []struct{ name, declaration string }{
		{"var", `var io=1`},
		{"const", `const io=1`},
		{"function", `func io(){}`},
		{"type", `type io struct{}`},
		{"grouped-alias", `type(io=int)`},
		{"occupied-fallbacks", `var(io=1;rewriteio=2;rewriteio2=3)`},
	} {
		t.Run(c.name, func(t *testing.T) {
			source := readDirSource(t, `package main;import("fmt";old "io/ioutil");func main(){n,e:=old.Discard.Write([]byte("abc"));fmt.Println(n,e)}`)
			sibling := readDirSource(t, "package main;"+c.declaration)
			files := map[string]string{"go.mod": "module example.com/review\n\ngo 1.16\n", "main.go": source, "sibling.go": sibling}
			before, e := independentNative(t, files)
			require.NoError(t, e, before)
			read := discardUnit(t, "./main.go", source)
			other := discardUnit(t, "sibling.go", sibling)
			// Mixed normalized paths must identify the same package. Reverse scan order too.
			for _, order := range [][]*golang.CompilationUnit{{read, other}, {other, read}} {
				audited, ctx := discardRun(t, &simplification.AuditDiscardMigration{}, order...)
				for i := range order {
					require.Same(t, order[i], audited[i])
				}
				rows := discardRows(ctx)
				require.Len(t, rows, 1)
				require.True(t, rows[0].Eligible)
				require.Empty(t, rows[0].HoldReason)
				out, _ := discardRun(t, &simplification.PreferIoDiscard{}, order...)
				index := 0
				if order[0] == other {
					index = 1
				}
				next := out[index].(*golang.CompilationUnit)
				printed := printer.Print(next)
				require.NotEqual(t, source, printed)
				generated := map[string]string{"go.mod": files["go.mod"], "main.go": printed, "sibling.go": sibling}
				after, e := independentNative(t, generated)
				require.NoError(t, e, after)
				require.Equal(t, before, after)
				fresh := discardUnit(t, "./main.go", printed)
				require.Equal(t, discardTypes(fresh), discardTypes(next))
				require.Equal(t, source, printer.Print(read))
				require.Equal(t, sibling, printer.Print(other))
				again, _ := discardRun(t, &simplification.PreferIoDiscard{}, next, other)
				require.Same(t, next, again[0])
			}
		})
	}
}

func TestIndependentDiscardAliasShadowAudit(t *testing.T) {
	for _, body := range []string{`type out struct{};_=out{}`, `type(out=int);_=out(1)`} {
		t.Run(body, func(t *testing.T) {
			source := readDirSource(t, `package main;import("fmt";out "io";old "io/ioutil");var w out.Writer;func main(){`+body+`;n,e:=old.Discard.Write([]byte("abc"));fmt.Println(n,e)}`)
			files := map[string]string{"go.mod": "module example.com/review\n\ngo 1.16\n", "main.go": source}
			before, e := independentNative(t, files)
			require.NoError(t, e, before)
			read := discardUnit(t, "main.go", source)
			audited, ctx := discardRun(t, &simplification.AuditDiscardMigration{}, read)
			require.Same(t, read, audited[0])
			rows := discardRows(ctx)
			require.Len(t, rows, 1)
			require.False(t, rows[0].Eligible)
			require.Equal(t, "existing io qualifier may be shadowed", rows[0].HoldReason)
			out, _ := discardRun(t, &simplification.PreferIoDiscard{}, read)
			require.Same(t, read, out[0])
			require.Equal(t, source, printer.Print(read))
		})
	}
}
