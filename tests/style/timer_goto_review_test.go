/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package style_test

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"

	"github.com/moderneinc/recipes-go/recipes/style"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTimerCleanupHoldsGotoLoopAcquisitions(t *testing.T) {
	for _, kind := range []string{"Ticker", "Timer"} {
		t.Run(kind, func(t *testing.T) {
			source := fmt.Sprintf(`package p
import "time"
func f(n int) {
again:
	{
		t := time.New%s(time.Second)
		<-t.C
	}
	n--
	if n > 0 { goto again }
}
`, kind)
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "main.go", source, 0)
			require.NoError(t, err)
			_, err = (&types.Config{Importer: importer.Default()}).Check("p", fset, []*ast.File{file}, nil)
			require.NoError(t, err)

			var r recipe.Recipe = &style.EnsureTickerStopped{}
			if kind == "Timer" {
				r = &style.EnsureTimerStopped{}
			}
			_, rows := timerRun(&style.AuditTimerCleanup{}, timerUnit(t, "main.go", source))
			require.Len(t, rows, 1)
			assert.False(t, rows[0].Eligible, "repeated acquisition must not be reported eligible")
			require.Contains(t, rows[0].Reason, "goto")
			test.NewRecipeSpec().WithRecipe(r).RewriteRun(t, test.Golang(source))
		})
	}
}

func TestTimerCleanupGotoHoldIsFunctionScoped(t *testing.T) {
	for name, source := range map[string]string{
		"other function": `package p
import "time"
func other(n int) { again: n--; if n > 0 { goto again } }
func f() { t := time.NewTicker(time.Second); <-t.C }
`,
		"nested function": `package p
import "time"
func f() {
	t := time.NewTicker(time.Second)
	func(n int) { again: n--; if n > 0 { goto again } }(2)
	<-t.C
}
`,
	} {
		t.Run(name, func(t *testing.T) {
			_, rows := timerRun(&style.AuditTimerCleanup{}, timerUnit(t, "main.go", source))
			require.Len(t, rows, 1)
			require.True(t, rows[0].Eligible, rows[0].Reason)
		})
	}
}

func TestTimerCleanupReviewIdempotence(t *testing.T) {
	for _, kind := range []string{"Ticker", "Timer"} {
		for name, body := range map[string]string{
			"conditional stop":      "if b { t.Stop() }\n\t<-t.C",
			"conditional defer":     "if b { defer t.Stop() }\n\t<-t.C",
			"deferred reactivation": "defer t.Reset(time.Second)\n\tdefer t.Stop()\n\t<-t.C",
		} {
			t.Run(kind+"/"+name, func(t *testing.T) {
				var r recipe.Recipe = &style.EnsureTickerStopped{}
				if kind == "Timer" {
					r = &style.EnsureTimerStopped{}
				}
				source := fmt.Sprintf("package p\nimport \"time\"\nfunc f(b bool) {\n\tt := time.New%s(time.Second)\n\t%s\n}\n", kind, body)
				cu := timerUnit(t, "main.go", source)
				out, rows := timerRun(r, cu)
				require.Len(t, rows, 1)
				require.True(t, rows[0].Eligible)
				printed := printer.Print(out)
				require.Contains(t, printed, "time.Second)\n\tdefer t.Stop()\n\t")
				require.Equal(t, strings.Count(source, "defer t.Stop()")+1, strings.Count(printed, "defer t.Stop()"))
				again, _ := timerRun(r, out)
				require.Same(t, out, again)
				fresh := timerUnit(t, "main.go", printed)
				again, _ = timerRun(r, fresh)
				require.Same(t, fresh, again)
				require.Equal(t, printed, printer.Print(again))
				fset := token.NewFileSet()
				file, err := parser.ParseFile(fset, "main.go", printed, 0)
				require.NoError(t, err)
				_, err = (&types.Config{Importer: importer.Default()}).Check("p", fset, []*ast.File{file}, nil)
				require.NoError(t, err)
			})
		}
	}
}
