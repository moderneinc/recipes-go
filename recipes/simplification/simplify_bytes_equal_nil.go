/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package simplification

import (
	"fmt"

	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	recipegolang "github.com/openrewrite/rewrite/rewrite-go/pkg/recipe/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/template"
)

var benB = template.Expr("benB")

// SimplifyBytesEqualNil replaces `bytes.Equal(b, nil)` and `bytes.Equal(nil, b)`
// with `len(b) == 0`.
// Staticcheck: S1003
type SimplifyBytesEqualNil struct {
	recipe.Base
}

func (r *SimplifyBytesEqualNil) Name() string {
	return "org.openrewrite.golang.codequality.SimplifyBytesEqualNil"
}
func (r *SimplifyBytesEqualNil) DisplayName() string {
	return "Simplify bytes.Equal nil check"
}
func (r *SimplifyBytesEqualNil) Description() string {
	return "Replace `bytes.Equal(b, nil)` and `bytes.Equal(nil, b)` with `len(b) == 0`."
}
func (r *SimplifyBytesEqualNil) Tags() []string {
	return []string{"cleanup", "simplification"}
}

var simplifyBytesEqualNilRight = template.NewRecipe(
	template.RecipeName("org.openrewrite.golang.codequality.SimplifyBytesEqualNil$Right"),
	template.WithDisplayName("bytes.Equal(b, nil) -> len(b) == 0"),
	template.WithBefore(fmt.Sprintf(`bytes.Equal(%s, nil)`, benB), template.Imports("bytes")),
	template.WithAfter(fmt.Sprintf(`len(%s) == 0`, benB)),
	template.WithCaptures(benB),
)

var simplifyBytesEqualNilLeft = template.NewRecipe(
	template.RecipeName("org.openrewrite.golang.codequality.SimplifyBytesEqualNil$Left"),
	template.WithDisplayName("bytes.Equal(nil, b) -> len(b) == 0"),
	template.WithBefore(fmt.Sprintf(`bytes.Equal(nil, %s)`, benB), template.Imports("bytes")),
	template.WithAfter(fmt.Sprintf(`len(%s) == 0`, benB)),
	template.WithCaptures(benB),
)

func (r *SimplifyBytesEqualNil) RecipeList() []recipe.Recipe {
	return []recipe.Recipe{simplifyBytesEqualNilRight, simplifyBytesEqualNilLeft, &recipegolang.RemoveImport{PackagePath: "bytes"}}
}
