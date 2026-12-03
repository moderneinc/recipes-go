/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package simplification

import (
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

type goModuleVersions struct{ modules map[string]string }

func newGoModuleVersions() *goModuleVersions { return &goModuleVersions{modules: map[string]string{}} }

type goModuleScanner struct {
	visitor.GoVisitor
	acc *goModuleVersions
}

func (v *goModuleScanner) VisitGoMod(gm *golang.GoMod, p any) java.Tree {
	version := ""
	for _, rp := range gm.Statements {
		if d, ok := rp.Element.(*golang.GoModDirective); ok && d.Keyword == "go" && len(d.Values) == 1 {
			version = d.Values[0].Text
		}
	}
	v.acc.modules[path.Dir(strings.ReplaceAll(gm.SourcePath, "\\", "/"))] = version
	return gm
}

var go116Version = regexp.MustCompile(`^([0-9]+)\.([0-9]+)(?:\.[0-9]+)?$`)

func (a *goModuleVersions) version(file string) (string, string) { return a.atLeast(file, 16) }

func (a *goModuleVersions) atLeast(file string, minimumMinor int) (string, string) {
	file = path.Clean(strings.ReplaceAll(file, "\\", "/"))
	best := ""
	for dir := range a.modules {
		if (dir == "." || strings.HasPrefix(file, dir+"/")) && (best == "" || (dir != "." && (best == "." || len(dir) > len(best)))) {
			best = dir
		}
	}
	version, ok := a.modules[best]
	m := go116Version.FindStringSubmatch(version)
	if !ok || m == nil {
		return version, "module Go version unavailable"
	}
	major, e1 := strconv.Atoi(m[1])
	minor, e2 := strconv.Atoi(m[2])
	if e1 != nil || e2 != nil {
		return version, "module Go version unavailable"
	}
	if major != 1 {
		return version, "module Go major version unsupported"
	}
	if minor < minimumMinor {
		return version, fmt.Sprintf("module targets Go before 1.%d", minimumMinor)
	}
	return version, ""
}
