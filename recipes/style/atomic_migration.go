/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package style

import (
	"path"
	"strings"

	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
	"golang.org/x/mod/semver"
)

// AtomicMigrationRow records evidence, never a claim that a conversion is safe.
type AtomicMigrationRow struct {
	SourcePath          string
	FunctionOwner       string
	Function            string
	Call                string
	Address             string
	AddressShape        string
	AddressType         string
	ExpectedAddressType string
	TypedAPI            string
	RequiredGoVersion   string
	ModuleGoVersion     string
	VersionStatus       string
	Limits              string
}

var AtomicMigrationTable = recipe.NewDataTable[AtomicMigrationRow](
	"org.openrewrite.golang.codequality.AtomicMigrationImpact",
	"Typed atomic migration impact",
	"Attributed sync/atomic free-function calls requiring whole-use review. Absence of a row is not proof of absence: unresolved calls, indirect function values and unselected build configurations are outside this audit.",
	[]recipe.ColumnDescriptor{
		{Name: "sourcePath", DisplayName: "Source path", Description: "File containing the call.", Type: "String"},
		{Name: "functionOwner", DisplayName: "Function owner", Description: "Actual declaring package from method attribution, not receiver spelling.", Type: "String"},
		{Name: "function", DisplayName: "Function", Description: "Attributed free function name.", Type: "String"},
		{Name: "call", DisplayName: "Call source", Description: "Written call before this audit adds its marker.", Type: "String"},
		{Name: "address", DisplayName: "Address source", Description: "Written first argument, without inferring its ownership.", Type: "String"},
		{Name: "addressShape", DisplayName: "Address shape", Description: "Syntactic address shape only; does not prove an eligible declaration or safe conversion.", Type: "String"},
		{Name: "addressType", DisplayName: "Address LST type", Description: "Attributed first-argument LST signature; pointer indirection may be erased and primitive names can differ from Go spelling. Unknown means missing attribution.", Type: "String"},
		{Name: "expectedAddressType", DisplayName: "API address parameter", Description: "Required address parameter of the resolved API, not proof of the actual argument or declaration type.", Type: "String"},
		{Name: "typedAPI", DisplayName: "Typed API to review", Description: "Possible typed counterpart, not an automatic replacement. Pointer element T requires separate proof.", Type: "String"},
		{Name: "requiredGoVersion", DisplayName: "Required Go version", Description: "Minimum Go API version for the typed counterpart: 1.19, or 1.23 for And/Or.", Type: "String"},
		{Name: "moduleGoVersion", DisplayName: "Module Go version", Description: "go directive from the nearest enclosing scanned go.mod; empty when unavailable. Toolchain directives do not raise this minimum.", Type: "String"},
		{Name: "versionStatus", DisplayName: "Version status", Description: "Whether the scanned module minimum supports the typed API; not conversion eligibility.", Type: "String"},
		{Name: "limits", DisplayName: "Review limits", Description: "Whole-program and declaration obligations not established by this call-site audit.", Type: "String"},
	})

func atomicImpact(mi *java.MethodInvocation, method, suffix string) AtomicMigrationRow {
	row := AtomicMigrationRow{
		FunctionOwner: java.FQNOf(mi.MethodType.DeclaringType), Function: mi.MethodType.Name,
		Call: strings.TrimSpace(printer.Print(mi)), AddressShape: "missing", AddressType: "unknown",
		TypedAPI: "atomic." + suffix + "." + method, RequiredGoVersion: "1.19",
		ExpectedAddressType: "*" + strings.ToLower(suffix),
		Limits:              "Call-site evidence only: review declaration/initialization, every atomic and non-atomic use, aliases/escapes, API/layout changes, alignment and copies after first use; no conversion safety proven. Missing attribution, indirect calls and other build configurations are not covered.",
	}
	if method == "And" || method == "Or" {
		row.RequiredGoVersion = "1.23"
	}
	if suffix == "Pointer" {
		row.ExpectedAddressType = "*unsafe.Pointer"
		row.TypedAPI = "atomic.Pointer[T]." + method
		row.Limits += " Prove the pointer element type T and all unsafe.Pointer conversions."
	}
	if len(mi.Arguments.Elements) > 0 {
		arg := mi.Arguments.Elements[0].Element
		row.Address = strings.TrimSpace(printer.Print(arg))
		row.AddressShape = atomicAddressShape(arg)
		if t := matcher.TypeOfExpression(arg); t != nil && !java.IsUnknown(t) {
			row.AddressType = java.TypeSignature(t)
		}
	}
	return row
}
func atomicAddressShape(e java.Expression) string {
	if paren, ok := e.(*java.Parentheses); ok {
		return atomicAddressShape(paren.Tree.Element)
	}
	if u, ok := e.(*golang.Unary); ok && u.Operator.Element == golang.AddressOf {
		switch u.Expression.(type) {
		case *java.Identifier:
			return "address of identifier"
		case *java.FieldAccess:
			return "address of field"
		case *java.ArrayAccess:
			return "address of indexed element"
		default:
			return "address of expression"
		}
	}
	switch e.(type) {
	case *java.Identifier:
		return "pointer identifier"
	case *java.FieldAccess:
		return "pointer field"
	default:
		return "pointer expression"
	}
}

// This scanner is private to the audit; it does not change the shared migration
// version helper. Nested modules, including those missing a go directive, win.
type atomicModules struct{ versions map[string]string }
type atomicModuleScanner struct {
	visitor.GoVisitor
	acc *atomicModules
}

func (v *atomicModuleScanner) VisitGoMod(gm *golang.GoMod, p any) java.Tree {
	version := ""
	for _, rp := range gm.Statements {
		if d, ok := rp.Element.(*golang.GoModDirective); ok && d.Keyword == "go" && len(d.Values) == 1 {
			version = d.Values[0].Text
		}
	}
	v.acc.versions[path.Dir(strings.ReplaceAll(gm.SourcePath, "\\", "/"))] = version
	return gm
}
func (a *atomicModules) version(file, required string) (string, string) {
	file = strings.ReplaceAll(file, "\\", "/")
	if strings.Contains("/"+file, "/vendor/") {
		return "", "vendor source; owning module Go minimum unavailable"
	}
	best := ""
	for dir := range a.versions {
		// The root is a fallback, not a path segment: "." must never tie
		// a one-letter nested module when map iteration visits it first.
		if dir == "." {
			if best == "" {
				best = dir
			}
			continue
		}
		if strings.HasPrefix(file, dir+"/") && (best == "" || best == "." || len(dir) > len(best)) {
			best = dir
		}
	}
	version, ok := a.versions[best]
	if !ok || !semver.IsValid("v"+version) {
		return version, "module Go version unavailable"
	}
	if semver.Compare("v"+version, "v"+required) < 0 {
		return version, "module minimum below typed API requirement"
	}
	return version, "module minimum supports typed API; migration still requires review"
}
