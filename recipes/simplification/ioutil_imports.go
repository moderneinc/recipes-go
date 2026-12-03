/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package simplification

import (
	"path"
	"strconv"

	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// Reuse an existing unshadowed qualifier, or pick a fresh one. Dot imports
// require an import-usage proof the current cleanup service does not provide.
func ioutilQualifier(cu *golang.CompilationUnit, packages map[string]map[string]bool, target string) (string, bool, string) {
	names := map[string]bool{}
	bindings := map[string]bool{}
	for name := range packages[readDirPackage(cu)] {
		names[name] = true
	}
	importNames := map[*java.Identifier]bool{}
	if cu.Imports != nil {
		for _, rp := range cu.Imports.Elements {
			visitor.Walk(rp.Element, func(t java.Tree) bool {
				if id, ok := t.(*java.Identifier); ok {
					importNames[id] = true
				}
				return true
			})
		}
	}
	visitor.Walk(cu, func(t java.Tree) bool {
		if id, ok := t.(*java.Identifier); ok {
			names[id.Name] = true
			if !importNames[id] && (id.FieldType != nil || !matcher.IsOfClassType(id.Type, target)) {
				bindings[id.Name] = true
			}
		}
		return true
	})
	if cu.Imports != nil {
		for _, rp := range cu.Imports.Elements {
			imp := rp.Element
			pkg := imp.Path()
			q := path.Base(pkg)
			if imp.Alias != nil {
				q = imp.Alias.Element.Name
			}
			names[q] = true
			if pkg == "io/ioutil" && q == "." {
				return "", false, "dot ioutil import requires import-usage review"
			}
			if pkg != target {
				continue
			}
			if q == "." || q == "_" {
				return "", false, "dot or blank " + target + " import requires import-usage review"
			}
			if bindings[q] {
				return "", false, "existing " + target + " qualifier may be shadowed"
			}
			return q, false, ""
		}
	}
	q := target
	for i := 1; names[q]; i++ {
		q = "rewrite" + target
		if i > 1 {
			q += strconv.Itoa(i)
		}
	}
	return q, true, ""
}
