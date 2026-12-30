/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style

import (
	"github.com/moderneinc/recipes-go/diagnostic"
	"strings"

	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// sqlKeywords lists SQL keywords that indicate a query string.
var sqlKeywords = []string{"SELECT", "INSERT", "UPDATE", "DELETE", "DROP"}

// AvoidSqlStringConcat finds string concatenation where the left operand is a
// string literal containing SQL keywords (SELECT, INSERT, UPDATE, DELETE, DROP).
// Building SQL queries via string concatenation is a common source of SQL
// injection vulnerabilities. Use parameterized queries instead.
type AvoidSqlStringConcat struct {
	recipe.Base
}

func (r *AvoidSqlStringConcat) Name() string {
	return "org.openrewrite.golang.codequality.AvoidSqlStringConcat"
}
func (r *AvoidSqlStringConcat) DisplayName() string { return "Avoid SQL string concatenation" }
func (r *AvoidSqlStringConcat) Description() string {
	return "Find string concatenation where the left operand contains SQL keywords. Use parameterized queries to avoid SQL injection."
}
func (r *AvoidSqlStringConcat) Tags() []string { return []string{"security"} }

func (r *AvoidSqlStringConcat) DiagnosticMappings() []diagnostic.Mapping {
	return []diagnostic.Mapping{
		{DiagnosticID: "G201", Tool: diagnostic.GolangciLint, HasFix: false},
		{DiagnosticID: "G202", Tool: diagnostic.GolangciLint, HasFix: false},
	}
}

func (r *AvoidSqlStringConcat) Editor() recipe.TreeVisitor {
	return visitor.Init(&avoidSqlStringConcatVisitor{})
}

type avoidSqlStringConcatVisitor struct {
	visitor.GoVisitor
}

func (v *avoidSqlStringConcatVisitor) VisitBinary(bin *java.Binary, p any) java.J {
	bin = v.GoVisitor.VisitBinary(bin, p).(*java.Binary)

	if bin.Operator.Element != java.Add {
		return bin
	}

	lit, ok := bin.Left.(*java.Literal)
	if !ok || !matcher.IsString(lit.Type) {
		return bin
	}

	upper := strings.ToUpper(lit.Source)
	for _, kw := range sqlKeywords {
		if strings.Contains(upper, kw) {
			return bin.WithMarkers(java.MarkupWarn(bin.Markers, "This looks like SQL built by joining strings. If any part comes from user input, it allows SQL injection. Use a parameterized query instead."))
		}
	}

	return bin
}
