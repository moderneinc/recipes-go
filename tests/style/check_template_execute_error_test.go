/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/style"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func TestCheckTemplateExecuteError(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.CheckTemplateExecuteError{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import (
				"html/template"
				"io"
			)

			func f(tmpl *template.Template, w io.Writer, data any) error {
				tmpl.Execute(w, data)
				return nil
			}
		`, `
			package main

			import (
				"html/template"
				"io"
			)

			func f(tmpl *template.Template, w io.Writer, data any) error {
				if err := tmpl.Execute(w, data); err != nil {
					return err
				}
				return nil
			}
		`),
	)
}

func TestCheckTemplateExecuteErrorTemplate(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.CheckTemplateExecuteError{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import (
				"html/template"
				"io"
			)

			func f(tmpl *template.Template, w io.Writer, data any) error {
				tmpl.ExecuteTemplate(w, "page", data)
				return nil
			}
		`, `
			package main

			import (
				"html/template"
				"io"
			)

			func f(tmpl *template.Template, w io.Writer, data any) error {
				if err := tmpl.ExecuteTemplate(w, "page", data); err != nil {
					return err
				}
				return nil
			}
		`),
	)
}

func TestCheckTemplateExecuteErrorNoChangeName(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.CheckTemplateExecuteError{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import "html/template"

			func f(tmpl *template.Template) {
				tmpl.Name()
			}
		`),
	)
}

func TestCheckTemplateExecuteErrorMarksWithoutErrorReturn(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.CheckTemplateExecuteError{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import (
				"html/template"
				"io"
			)

			func f(tmpl *template.Template, w io.Writer, data any) {
				tmpl.Execute(w, data)
			}
		`, `
			package main

			import (
				"html/template"
				"io"
			)

			func f(tmpl *template.Template, w io.Writer, data any) {
				/*~~(The error from this call is dropped, so a template that fails goes unnoticed. Check it, then return it or log it.)~~>*/tmpl.Execute(w, data)
			}
		`),
	)
}

// A multi-value result like (int, error) is marked, because `return err` alone doesn't compile there.
func TestCheckTemplateExecuteErrorMarksMultiReturn(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.CheckTemplateExecuteError{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import (
				"html/template"
				"io"
			)

			func f(tmpl *template.Template, w io.Writer) (int, error) {
				tmpl.Execute(w, nil)
				return 0, nil
			}
		`, `
			package main

			import (
				"html/template"
				"io"
			)

			func f(tmpl *template.Template, w io.Writer) (int, error) {
				/*~~(The error from this call is dropped, so a template that fails goes unnoticed. Check it, then return it or log it.)~~>*/tmpl.Execute(w, nil)
				return 0, nil
			}
		`),
	)
}

func TestCheckTemplateExecuteErrorMarksInClosureWithoutErrorReturn(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.CheckTemplateExecuteError{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			import (
				"net/http"
				"text/template"
			)

			func serve(tmpl *template.Template) error {
				http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
					tmpl.Execute(w, nil)
				})
				return http.ListenAndServe(":8080", nil)
			}
		`, `
			package main

			import (
				"net/http"
				"text/template"
			)

			func serve(tmpl *template.Template) error {
				http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
					/*~~(The error from this call is dropped, so a template that fails goes unnoticed. Check it, then return it or log it.)~~>*/tmpl.Execute(w, nil)
				})
				return http.ListenAndServe(":8080", nil)
			}
		`),
	)
}

func TestCheckTemplateExecuteErrorNoChangeOtherExecute(t *testing.T) {
	spec := test.NewRecipeSpec().WithRecipe(&style.CheckTemplateExecuteError{})
	spec.RewriteRun(t,
		test.Golang(`
			package main

			type command struct{}

			func (c *command) Execute() (int, error) { return 0, nil }

			func f(c *command) error {
				c.Execute()
				return nil
			}

			func g(c *command) {
				c.Execute()
			}
		`),
	)
}
