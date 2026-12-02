/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package style_test

import (
	"github.com/moderneinc/recipes-go/recipes/style"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
	"strings"
	"testing"
)

func TestTimerCleanupPreservesOwnership(t *testing.T) {
	for _, kind := range []string{"Ticker", "Timer"} {
		t.Run(kind, func(t *testing.T) {
			var r recipe.Recipe = &style.EnsureTickerStopped{}
			if kind == "Timer" {
				r = &style.EnsureTimerStopped{}
			}
			cases := map[string]string{
				"returned resource":        "func f() *time." + kind + " { t := time.New" + kind + "(time.Second); return t }",
				"returned channel":         "func f() <-chan time.Time { t := time.New" + kind + "(time.Second); return t.C }",
				"stored and captured":      "type owner struct { t *time." + kind + " }; func (p *owner) Start() { t := time.New" + kind + "(time.Second); p.t=t; go func(){ <-t.C; t.Stop() }() }",
				"channel passed away":      "func consume(<-chan time.Time) {}; func f() { t := time.New" + kind + "(time.Second); consume(t.C) }",
				"direct async receiver":    "func f() { t := time.New" + kind + "(time.Second); go t.Stop() }",
				"reassigned result":        "func f() { t := time.New" + kind + "(time.Second); t = time.New" + kind + "(time.Minute); <-t.C }",
				"existing variable":        "var t *time." + kind + "; func f() { t = time.New" + kind + "(time.Second) }",
				"blank result":             "func f() { _ = time.New" + kind + "(time.Second) }",
				"explicit stop":            "func f() { t := time.New" + kind + "(time.Second); <-t.C; t.Stop() }",
				"acquired in loop":         "func f() { for i:=0;i<2;i++ { t:=time.New" + kind + "(time.Second); <-t.C } }",
				"closure captures channel": "func f() { t := time.New" + kind + "(time.Second); ch:=t.C; go func(){ <-ch }() }",
			}
			for name, source := range cases {
				t.Run(name, func(t *testing.T) {
					test.NewRecipeSpec().WithRecipe(r).RewriteRun(t, test.Golang("package main\nimport \"time\"\n"+source))
				})
			}
		})
	}
}

func TestTimerCleanupKeepsLocalLifetime(t *testing.T) {
	for _, kind := range []string{"Ticker", "Timer"} {
		t.Run(kind, func(t *testing.T) {
			var r recipe.Recipe = &style.EnsureTickerStopped{}
			if kind == "Timer" {
				r = &style.EnsureTimerStopped{}
			}
			for name, body := range map[string]string{
				"receive": "<-t.C",
				"select":  "select { case <-t.C: case <-done: }",
				"range":   "for range t.C { break }",
				"reset":   "t.Reset(time.Second)\n\t<-t.C",
			} {
				t.Run(name, func(t *testing.T) {
					before := "package main\nimport \"time\"\nfunc f(done <-chan struct{}) {\n\tt := time.New" + kind + "(time.Second)\n\t" + body + "\n}\n"
					after := strings.Replace(before, "\n\t"+body, "\n\tdefer t.Stop()\n\t"+body, 1)
					test.NewRecipeSpec().WithRecipe(r).RewriteRun(t, test.Golang(before, after))
				})
			}
			before := "package main\nimport \"time\"\nfunc f() { t := time.New" + kind + "(time.Second); <-t.C }"
			after := strings.Replace(before, "; <-t.C", "; defer t.Stop(); <-t.C", 1)
			test.NewRecipeSpec().WithRecipe(r).RewriteRun(t, test.Golang(before, after))
		})
	}
}

func TestTimerCleanupDoesNotTreatConditionalStopAsComplete(t *testing.T) {
	for _, kind := range []string{"Ticker", "Timer"} {
		t.Run(kind, func(t *testing.T) {
			var r recipe.Recipe = &style.EnsureTickerStopped{}
			if kind == "Timer" {
				r = &style.EnsureTimerStopped{}
			}
			before := "package main\nimport \"time\"\nfunc f(stop bool) {\n\tt := time.New" + kind + "(time.Second)\n\tif stop {\n\t\tt.Stop()\n\t}\n\twork()\n}\n"
			after := strings.Replace(before, "\n\tif stop", "\n\tdefer t.Stop()\n\tif stop", 1)
			test.NewRecipeSpec().WithRecipe(r).RewriteRun(t, test.Golang(before, after))
		})
	}
}

func TestTimerCleanupCoversEarlyExitAndReactivation(t *testing.T) {
	for _, kind := range []string{"Ticker", "Timer"} {
		t.Run(kind, func(t *testing.T) {
			var r recipe.Recipe = &style.EnsureTickerStopped{}
			if kind == "Timer" {
				r = &style.EnsureTimerStopped{}
			}
			for name, body := range map[string]string{
				"conditional defer":     "if stop { defer t.Stop() }\n\t<-t.C",
				"return before defer":   "if stop { return }\n\tdefer t.Stop()\n\t<-t.C",
				"panic before defer":    "mightPanic()\n\tdefer t.Stop()\n\t<-t.C",
				"reset after stop":      "t.Stop()\n\tt.Reset(time.Second)\n\t<-t.C",
				"deferred reactivation": "defer t.Reset(time.Second)\n\tdefer t.Stop()\n\t<-t.C",
			} {
				t.Run(name, func(t *testing.T) {
					before := "package main\nimport \"time\"\nfunc mightPanic() {}\nfunc f(stop bool) {\n\tt := time.New" + kind + "(time.Second)\n\t" + body + "\n}\n"
					after := strings.Replace(before, "(time.Second)\n\t"+body, "(time.Second)\n\tdefer t.Stop()\n\t"+body, 1)
					test.NewRecipeSpec().WithRecipe(r).RewriteRun(t, test.Golang(before, after))
				})
			}
		})
	}
}
