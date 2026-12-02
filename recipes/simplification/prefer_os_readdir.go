/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package simplification

import (
	"fmt"
	"github.com/google/uuid"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"

	"github.com/moderneinc/recipes-go/diagnostic"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	recipegolang "github.com/openrewrite/rewrite/rewrite-go/pkg/recipe/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/template"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

var rdirName = template.Expr("rdirName")

// PreferOsReadDir replaces `ioutil.ReadDir(name)` with `os.ReadDir(name)` (Go 1.16+).
// Staticcheck: SA1019 (deprecated)
type PreferOsReadDir struct {
	recipe.ScanningBase
}

func (r *PreferOsReadDir) Name() string {
	return "org.openrewrite.golang.codequality.PreferOsReadDir"
}
func (r *PreferOsReadDir) DisplayName() string {
	return "Prefer os.ReadDir"
}
func (r *PreferOsReadDir) Description() string {
	return "Replace typed ioutil.ReadDir calls in Go 1.16+ modules when a checked error precedes result use and all entries are used only for Name or IsDir. Preserve metadata-dependent, escaping, reused or unattributed values, partial-result observations and old or unknown module versions; update result and method attribution."
}
func (r *PreferOsReadDir) Tags() []string { return []string{"cleanup", "simplification"} }

func (r *PreferOsReadDir) DiagnosticMappings() []diagnostic.Mapping {
	return []diagnostic.Mapping{
		{DiagnosticID: "SA1019", Tool: diagnostic.Staticcheck, HasFix: true},
	}
}

var (
	readDirTemplate = template.ExpressionTemplate(fmt.Sprintf(`os.ReadDir(%s)`, rdirName)).
		Captures(rdirName).Imports("os").Build()
)

func (r *PreferOsReadDir) InitialValue(*recipe.ExecutionContext) any { return newGoModuleVersions() }
func (r *PreferOsReadDir) Scanner(acc any) recipe.TreeVisitor {
	return visitor.Init(&goModuleScanner{acc: acc.(*goModuleVersions)})
}
func (r *PreferOsReadDir) Editor() recipe.TreeVisitor { return r.EditorWithData(newGoModuleVersions()) }
func (r *PreferOsReadDir) EditorWithData(acc any) recipe.TreeVisitor {
	return visitor.Init(&preferOsReadDirVisitor{acc: acc.(*goModuleVersions)})
}

type preferOsReadDirVisitor struct {
	visitor.GoVisitor
	acc          *goModuleVersions
	replacements map[uuid.UUID]*readDirPlan
	bindings     map[*java.JavaTypeVariable]*java.JavaTypeVariable
	calls        map[uuid.UUID]*java.JavaTypeMethod
	indexed      map[uuid.UUID]java.JavaType
}

func (v *preferOsReadDirVisitor) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	v.replacements = map[uuid.UUID]*readDirPlan{}
	v.bindings = map[*java.JavaTypeVariable]*java.JavaTypeVariable{}
	v.calls = map[uuid.UUID]*java.JavaTypeMethod{}
	v.indexed = map[uuid.UUID]java.JavaType{}
	qualifier := ""
	add := false
	for _, plan := range readDirPlans(cu, v.acc) {
		if plan.reason != "" {
			continue
		}
		v.replacements[plan.call.ID] = plan
		for old, next := range plan.bindings {
			v.bindings[old] = next
		}
		for id, mt := range plan.calls {
			v.calls[id] = mt
		}
		for id, t := range plan.indexed {
			v.indexed[id] = t
		}
		qualifier, add = plan.qualifier, plan.addImport
	}
	if len(v.replacements) == 0 {
		return cu
	}
	if add {
		var alias *string
		if qualifier != "os" {
			alias = &qualifier
		}
		recipegolang.MaybeAddImport(v, "os", alias, false)
	}
	v.DoAfterVisit(recipe.Service[*recipegolang.ImportService](nil).RemoveUnusedImportsVisitor())
	return v.GoVisitor.VisitCompilationUnit(cu, p)
}
func (v *preferOsReadDirVisitor) VisitIdentifier(id *java.Identifier, p any) java.J {
	id = v.GoVisitor.VisitIdentifier(id, p).(*java.Identifier)
	if binding := v.bindings[id.FieldType]; binding != nil {
		copy := *id
		copy.FieldType = binding
		copy.Type = binding.Type
		return &copy
	}
	return id
}
func (v *preferOsReadDirVisitor) VisitArrayAccess(access *java.ArrayAccess, p any) java.J {
	access = v.GoVisitor.VisitArrayAccess(access, p).(*java.ArrayAccess)
	if t := v.indexed[access.ID]; t != nil {
		copy := *access
		copy.Type = t
		return &copy
	}
	return access
}
func (v *preferOsReadDirVisitor) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	mi = v.GoVisitor.VisitMethodInvocation(mi, p).(*java.MethodInvocation)
	if plan := v.replacements[mi.ID]; plan != nil {
		copy := *plan.replacement
		copy.ID = mi.ID
		copy.Prefix = mi.Prefix
		copy.Markers = mi.Markers
		copy.Arguments = mi.Arguments
		name := *mi.Name
		name.Type = copy.MethodType
		copy.Name = &name
		selectCopy := *copy.Select
		qualifier := *(selectCopy.Element.(*java.Identifier))
		qualifier.Name = plan.qualifier
		if mi.Select != nil {
			qualifier.Prefix = mi.Select.Element.GetPrefix()
			selectCopy.After = mi.Select.After
		}
		selectCopy.Element = &qualifier
		copy.Select = &selectCopy
		return &copy
	}
	if mt := v.calls[mi.ID]; mt != nil {
		copy := *mi
		copy.MethodType = mt
		name := *mi.Name
		name.Type = mt
		copy.Name = &name
		return &copy
	}
	return mi
}
