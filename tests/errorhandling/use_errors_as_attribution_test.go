/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package errorhandling_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/openrewrite/rewrite/rewrite-go/pkg/matcher"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

type errorsAsAttribution struct {
	visitor.GoVisitor
	t            *testing.T
	calls        []string
	targets      []string
	declarations map[*java.JavaTypeVariable]bool
}

func (v *errorsAsAttribution) VisitVariableDeclarations(d *java.VariableDeclarations, p any) java.J {
	if d.TypeExpr != nil {
		for _, rp := range d.Variables {
			if rp.Element.Name.Name == "e" && rp.Element.Initializer == nil {
				id := rp.Element.Name
				if id.Type == nil || id.FieldType == nil || !matcher.IsSameGoType(id.Type, id.FieldType.Type) {
					v.t.Fatal("new target declaration lost attribution")
				}
				v.declarations[id.FieldType] = true
			}
		}
	}
	return v.GoVisitor.VisitVariableDeclarations(d, p)
}
func (v *errorsAsAttribution) VisitMethodInvocation(m *java.MethodInvocation, p any) java.J {
	if matcher.NewMethodMatcher("errors As(..)").Matches(m) {
		// This matcher is also a minimal downstream recipe: it must find the new
		// calls without reparsing or trusting their printed spelling.
		mt := m.MethodType
		if len(mt.ParameterTypes) != 2 {
			v.t.Fatal("As signature")
		}
		v.calls = append(v.calls, fmt.Sprintf("%s.%s(%s,%s)%s", matcher.GetFullyQualifiedName(mt.DeclaringType), mt.Name, matcher.GetFullyQualifiedName(mt.ParameterTypes[0]), matcher.GetFullyQualifiedName(mt.ParameterTypes[1]), matcher.GetFullyQualifiedName(mt.ReturnType)))
		u, ok := m.Arguments.Elements[1].Element.(*golang.Unary)
		if !ok || u.Operator.Element != golang.AddressOf {
			v.t.Fatal("As address argument")
		}
		id, ok := u.Expression.(*java.Identifier)
		if !ok || id.Type == nil || id.FieldType == nil || !matcher.IsSameGoType(id.Type, id.FieldType.Type) {
			v.t.Fatal("address reference lost attribution")
		}
		if !matcher.IsSameGoType(u.Type, id.Type) {
			v.t.Fatal("address expression lost its Go type")
		}
		if !v.declarations[id.FieldType] {
			v.t.Fatal("address reference differs from declaration binding")
		}
		owner, ok := id.FieldType.Owner.(*java.JavaTypeMethod)
		if !ok {
			v.t.Fatal("target owner missing")
		}
		v.targets = append(v.targets, fmt.Sprintf("%s:%s:%s:%s", id.Name, matcher.GetFullyQualifiedName(id.Type), id.FieldType.Name, owner.Name))
	}
	return v.GoVisitor.VisitMethodInvocation(m, p)
}
func TestUseErrorsAsAttributionAndChaining(t *testing.T) {
	sources := map[string]string{"main.go": errorsAsSimple, "go.mod": "module witness\ngo 1.13\n"}
	trees, paths := errorsAsParse(t, sources, false)
	after := errorsAsApply(t, trees, recipe.NewExecutionContext())
	actual := visitor.Init(&errorsAsAttribution{t: t, declarations: map[*java.JavaTypeVariable]bool{}})
	for i, n := range after {
		actual.Visit(n, nil)
		sources[paths[i]] = printer.Print(n)
	}
	if len(actual.calls) != 1 || actual.calls[0] != "errors.As(error,any)bool" {
		t.Fatalf("stdlib call not attributable: %+v", actual.calls)
	}
	reparsed, _ := errorsAsParse(t, sources, false)
	expected := visitor.Init(&errorsAsAttribution{t: t, declarations: map[*java.JavaTypeVariable]bool{}})
	for _, n := range reparsed {
		expected.Visit(n, nil)
	}
	if !reflect.DeepEqual(actual.calls, expected.calls) || !reflect.DeepEqual(actual.targets, expected.targets) {
		t.Fatalf("fresh compiler differs: %v %v / %v %v", actual.calls, actual.targets, expected.calls, expected.targets)
	}
}

func TestUseErrorsAsCommentsAndSeparators(t *testing.T) {
	source := strings.Replace(errorsAsSimple, " if e, ok", " // leading-once\n if e, ok", 1)
	source = strings.Replace(source, "; ok { _ = e; _ = ok }", "; /*condition-once*/ ok { /*body-once*/ _ = e; _ = ok } else { /*else-once*/ _ = e; _ = ok }; /*trailing-once*/", 1)
	sources := map[string]string{"main.go": source, "go.mod": "module witness\ngo 1.13\n"}
	baseline := errorsAsRun(t, sources)
	trees, paths := errorsAsParse(t, sources, false)
	ctx := recipe.NewExecutionContext()
	after := errorsAsApply(t, trees, ctx)
	for i, n := range after {
		sources[paths[i]] = printer.Print(n)
	}
	output := sources["main.go"]
	if !strings.Contains(output, "errors.As") {
		t.Fatal("supported comments unexpectedly held")
	}
	for _, c := range []string{"leading-once", "condition-once", "body-once", "else-once", "trailing-once"} {
		if strings.Count(output, c) != 1 {
			t.Errorf("comment %s lost or duplicated\n%s", c, output)
		}
	}
	if got := errorsAsRun(t, sources); got != baseline {
		t.Fatalf("stdout %q != %q", got, baseline)
	}
	if len(errorsAsRows(ctx)) != 0 {
		t.Fatal("rewritten candidate has held row")
	}
}

// Incomplete LST controls are not represented as compilable source witnesses.
// They remove evidence from a valid parsed program and must fail closed.
type errorsAsEraseType struct {
	visitor.GoVisitor
	mode string
}

func (v *errorsAsEraseType) VisitIdentifier(id *java.Identifier, p any) java.J {
	n := *id
	switch {
	case v.mode == "operand_unknown" && id.Name == "err":
		n.Type = java.UnknownType
	case v.mode == "operand_shallow" && id.Name == "err":
		n.Type = &java.JavaTypeShallowClass{JavaTypeClass: java.JavaTypeClass{FullyQualifiedName: "error", Kind: "Interface"}}
	case v.mode == "operand_incomplete_error" && id.Name == "err":
		n.Type = &java.JavaTypeClass{Kind: "Interface", FullyQualifiedName: "error"}
	case v.mode == "target_unknown" && id.Name == "e":
		n.Type = java.UnknownType
	case v.mode == "binding_unknown" && id.Name == "e":
		n.FieldType = nil
	case v.mode == "concrete_unproven" && id.Name == "e":
		n.Type = &java.JavaTypeClass{Kind: "Class", FullyQualifiedName: "main.E"}
	default:
		return id
	}
	return &n
}
func TestUseErrorsAsIncompleteAttribution(t *testing.T) {
	for _, mode := range []string{"operand_unknown", "operand_shallow", "operand_incomplete_error", "target_unknown", "binding_unknown", "concrete_unproven"} {
		t.Run(mode, func(t *testing.T) {
			trees, _ := errorsAsParse(t, map[string]string{"main.go": errorsAsSimple, "go.mod": "module witness\ngo 1.25\n"}, false)
			erase := visitor.Init(&errorsAsEraseType{mode: mode})
			for i, n := range trees {
				trees[i] = erase.Visit(n, nil)
			}
			ctx := recipe.NewExecutionContext()
			after := errorsAsApply(t, trees, ctx)
			for i, n := range after {
				if n != trees[i] {
					t.Fatal("rewrote without proof")
				}
			}
			if rows := errorsAsRows(ctx); len(rows) != 1 {
				t.Fatalf("want one held row, got %+v", rows)
			}
		})
	}
}
