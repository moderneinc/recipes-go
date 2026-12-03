/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package style

import (
	"strings"

	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// atomicMethodPrefixes lists the sync/atomic free-function prefixes.
var atomicMethodPrefixes = []string{
	"CompareAndSwap", // must be before "Swap" to match first
	"Swap",
	"Add",
	"Load",
	"Store",
	"And",
	"Or",
}

// atomicTypeSuffixes lists the type suffixes that can follow a method prefix.
var atomicTypeSuffixes = map[string]bool{
	"Int32":   true,
	"Int64":   true,
	"Uint32":  true,
	"Uint64":  true,
	"Uintptr": true,
	"Pointer": true,
}

// parseAtomicFunc splits a function name like "AddInt32" into ("Add", "Int32").
// Returns ("", "") if the name does not match a known atomic function.
func parseAtomicFunc(name string) (method, typeSuffix string) {
	for _, prefix := range atomicMethodPrefixes {
		if strings.HasPrefix(name, prefix) {
			suffix := name[len(prefix):]
			if atomicTypeSuffixes[suffix] && !(suffix == "Pointer" && (prefix == "Add" || prefix == "And" || prefix == "Or")) {
				return prefix, suffix
			}
		}
	}
	return "", ""
}

// FindDeprecatedAtomicFunctions audits sync/atomic free-function calls. The legacy
// recipe ID is retained for compatibility; these functions are not deprecated.
// Typed atomics require declaration and whole-use migration, never just a call edit.
type FindDeprecatedAtomicFunctions struct{ recipe.ScanningBase }

func (r *FindDeprecatedAtomicFunctions) Name() string {
	return "org.openrewrite.golang.codequality.FindDeprecatedAtomicFunctions"
}
func (r *FindDeprecatedAtomicFunctions) DisplayName() string { return "Assess typed atomic migration" }
func (r *FindDeprecatedAtomicFunctions) Description() string {
	return "Find attributed sync/atomic free-function calls and report migration impact for typed atomics (Go 1.19+, or 1.23+ for And/Or). These functions are not deprecated. Preserve declarations and uses; review ownership, copies, aliases, escaping addresses, non-atomic access and module compatibility before conversion."
}
func (r *FindDeprecatedAtomicFunctions) Tags() []string { return []string{"style", "concurrency"} }
func (r *FindDeprecatedAtomicFunctions) DataTables() []recipe.DataTableDescriptor {
	return []recipe.DataTableDescriptor{AtomicMigrationTable.Descriptor()}
}
func (r *FindDeprecatedAtomicFunctions) InitialValue(*recipe.ExecutionContext) any {
	return &atomicModules{versions: map[string]string{}}
}
func (r *FindDeprecatedAtomicFunctions) Scanner(acc any) recipe.TreeVisitor {
	return visitor.Init(&atomicModuleScanner{acc: acc.(*atomicModules)})
}
func (r *FindDeprecatedAtomicFunctions) Editor() recipe.TreeVisitor {
	return r.EditorWithData(r.InitialValue(nil))
}
func (r *FindDeprecatedAtomicFunctions) EditorWithData(acc any) recipe.TreeVisitor {
	return visitor.Init(&findDeprecatedAtomicFunctionsVisitor{modules: acc.(*atomicModules)})
}

const atomicReviewMessage = "sync/atomic migration candidate; review declarations and all uses before adopting typed atomics"

type findDeprecatedAtomicFunctionsVisitor struct {
	visitor.GoVisitor
	modules    *atomicModules
	sourcePath string
}

func (v *findDeprecatedAtomicFunctionsVisitor) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	v.sourcePath = cu.SourcePath
	return v.GoVisitor.VisitCompilationUnit(cu, p)
}
func (v *findDeprecatedAtomicFunctionsVisitor) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	mi = v.GoVisitor.VisitMethodInvocation(mi, p).(*java.MethodInvocation)
	if mi.Name == nil || mi.MethodType == nil || java.FQNOf(mi.MethodType.DeclaringType) != "sync/atomic" || mi.MethodType.Name != mi.Name.Name {
		return mi
	}
	method, suffix := parseAtomicFunc(mi.Name.Name)
	if method == "" {
		return mi
	}
	if ctx, ok := p.(*recipe.ExecutionContext); ok {
		row := atomicImpact(mi, method, suffix)
		row.SourcePath = v.sourcePath
		row.ModuleGoVersion, row.VersionStatus = v.modules.version(v.sourcePath, row.RequiredGoVersion)
		AtomicMigrationTable.InsertRow(ctx, row)
	}
	return mi.WithMarkers(java.MarkupInfo(mi.Markers, atomicReviewMessage))
}
