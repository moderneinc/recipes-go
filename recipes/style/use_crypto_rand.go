/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style

import (
	"github.com/moderneinc/recipes-go/diagnostic"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// mathRandMethods lists the commonly used math/rand functions that may
// indicate insecure randomness.
var mathRandMethods = map[string]bool{
	"Intn":    true,
	"Int":     true,
	"Int31":   true,
	"Int31n":  true,
	"Int63":   true,
	"Int63n":  true,
	"Float32": true,
	"Float64": true,
	"Seed":    true,
	"Read":    true,
}

// Matching on the declaring package keeps out `crypto/rand`, which is also
// referred to as `rand` and has a Read and an Int of its own.
var (
	mathRand   = matcher.NewMethodMatcher("math/rand *(..)")
	mathRandV2 = matcher.NewMethodMatcher("math/rand/v2 *(..)")
)

// UseCryptoRand finds usage of `math/rand` functions such as `rand.Intn`,
// `rand.Int`, `rand.Float64`, etc. For security-sensitive code, `crypto/rand`
// should be used instead.
type UseCryptoRand struct {
	recipe.Base
}

func (r *UseCryptoRand) Name() string {
	return "org.openrewrite.golang.codequality.UseCryptoRand"
}
func (r *UseCryptoRand) DisplayName() string { return "Use crypto/rand" }
func (r *UseCryptoRand) Description() string {
	return "Find usage of `math/rand` functions. Consider using `crypto/rand` for security-sensitive randomness."
}
func (r *UseCryptoRand) Tags() []string { return []string{"style", "security"} }

func (r *UseCryptoRand) DiagnosticMappings() []diagnostic.Mapping {
	return []diagnostic.Mapping{
		{DiagnosticID: "G404", Tool: diagnostic.GolangciLint, HasFix: false},
	}
}

func (r *UseCryptoRand) Editor() recipe.TreeVisitor {
	return visitor.Init(&useCryptoRandVisitor{})
}

type useCryptoRandVisitor struct {
	visitor.GoVisitor
}

func (v *useCryptoRandVisitor) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	mi = v.GoVisitor.VisitMethodInvocation(mi, p).(*java.MethodInvocation)

	if !mathRandMethods[mi.Name.Name] || !(mathRand.Matches(mi) || mathRandV2.Matches(mi)) {
		return mi
	}

	return mi.WithMarkers(java.MarkupInfo(mi.Markers, "Values from `math/rand` can be predicted. Use `crypto/rand` for tokens, keys and anything else that has to stay secret."))
}
