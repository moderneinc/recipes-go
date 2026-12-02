/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
package simplification_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/moderneinc/recipes-go/recipes/simplification"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
	"github.com/stretchr/testify/require"
)

func applyReadDir(t *testing.T, r recipe.ScanningRecipe, cu *golang.CompilationUnit) (*golang.CompilationUnit, *recipe.ExecutionContext) {
	t.Helper()
	ctx := recipe.NewExecutionContext()
	ctx.PutMessage(recipe.DataTableStoreKey, recipe.NewInMemoryDataTableStore())
	mod, err := parser.ParseGoModFile("go.mod", "module example.com/app\n\ngo 1.16\n")
	require.NoError(t, err)
	acc := r.InitialValue(ctx)
	scanner := r.Scanner(acc)
	scanner.Visit(mod, ctx)
	scanner.Visit(cu, ctx)
	editor := r.EditorWithData(acc)
	next := editor.Visit(cu, ctx)
	next = visitor.DrainAfterVisits(editor, next, ctx)
	return next.(*golang.CompilationUnit), ctx
}

func TestPreferOsReadDirMatchesFreshCompilerAttribution(t *testing.T) {
	source := readDirSource(t, `package main;import "io/ioutil";func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};_=len(entries);_=entries[0].Name();for i,entry:=range entries{_=i;_=entry.Name();_=entry.IsDir();func(){_=entry.Name()}()};return nil}`)
	before, err := parser.NewGoParser().Parse("main.go", source)
	require.NoError(t, err)
	original := readDirTypes(before)
	after, _ := applyReadDir(t, &simplification.PreferOsReadDir{}, before)
	require.NotEqual(t, source, printer.Print(after))
	fresh, err := parser.NewGoParser().Parse("main.go", printer.Print(after))
	require.NoError(t, err)
	require.Equal(t, readDirTypes(fresh), readDirTypes(after), "changed bindings, call signatures and identifier types must match a fresh compiler parse")
	require.Equal(t, original, readDirTypes(before), "the input tree and shared type objects must remain immutable")
	again, _ := applyReadDir(t, &simplification.PreferOsReadDir{}, after)
	require.Same(t, after, again)
}

type readDirTypeView struct {
	visitor.GoVisitor
	types    []string
	bindings map[*java.JavaTypeVariable]int
}

func (v *readDirTypeView) VisitIdentifier(id *java.Identifier, p any) java.J {
	if id.Name == "entries" || id.Name == "entry" {
		binding := "unbound"
		if id.FieldType != nil {
			n, ok := v.bindings[id.FieldType]
			if !ok {
				n = len(v.bindings)
				v.bindings[id.FieldType] = n
			}
			binding = fmt.Sprintf("%d:%s", n, readDirType(id.FieldType.Type))
		}
		v.types = append(v.types, id.Name+":"+readDirType(id.Type)+":"+binding)
	}
	return v.GoVisitor.VisitIdentifier(id, p)
}
func (v *readDirTypeView) VisitMethodInvocation(call *java.MethodInvocation, p any) java.J {
	v.types = append(v.types, "call:"+readDirType(call.MethodType)+":name:"+readDirType(call.Name.Type))
	return v.GoVisitor.VisitMethodInvocation(call, p)
}
func (v *readDirTypeView) VisitArrayAccess(a *java.ArrayAccess, p any) java.J {
	v.types = append(v.types, "index:"+readDirType(a.Type))
	return v.GoVisitor.VisitArrayAccess(a, p)
}
func readDirTypes(cu *golang.CompilationUnit) []string {
	v := &readDirTypeView{bindings: map[*java.JavaTypeVariable]int{}}
	visitor.Init(v).Visit(cu, nil)
	return v.types
}
func readDirType(t java.JavaType) string {
	switch n := t.(type) {
	case nil:
		return "unknown"
	case *java.JavaTypeClass:
		if n == nil {
			return "unknown"
		}
		return n.FullyQualifiedName
	case *java.JavaTypePrimitive:
		return n.Keyword
	case *java.JavaTypeArray:
		return "[]" + readDirType(n.ElemType)
	case *java.JavaTypeParameterized:
		var args []string
		for _, a := range n.TypeParameters {
			args = append(args, readDirType(a))
		}
		return readDirType(n.Type) + "[" + strings.Join(args, ",") + "]"
	case *java.JavaTypeMethod:
		if n == nil {
			return "unknown"
		}
		var args []string
		for _, a := range n.ParameterTypes {
			args = append(args, readDirType(a))
		}
		return readDirType(n.DeclaringType) + "." + n.Name + "(" + strings.Join(args, ",") + ")->" + readDirType(n.ReturnType)
	default:
		return fmt.Sprintf("%T", t)
	}
}

func TestAuditReadDirMigrationReportsWithoutChangingTrees(t *testing.T) {
	source := readDirSource(t, `package main;import "io/ioutil";func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};for _,entry:=range entries{_=entry.Name()};return nil}`)
	cu, err := parser.NewGoParser().Parse("main.go", source)
	require.NoError(t, err)
	after, ctx := applyReadDir(t, &simplification.AuditReadDirMigration{}, cu)
	require.Same(t, cu, after)
	require.Equal(t, source, printer.Print(after))
	value, ok := ctx.GetMessage(recipe.DataTableStoreKey)
	require.True(t, ok)
	rows := value.(recipe.DataTableStore).GetRows(simplification.ReadDirMigrationTable.Descriptor().Name, "")
	require.Len(t, rows, 1)
	row := rows[0].(simplification.ReadDirMigrationRow)
	require.True(t, row.Eligible)
	require.Equal(t, "1.16", row.ModuleGoVersion)
	require.Empty(t, row.HoldReason)
}

type readDirDamage struct {
	visitor.GoVisitor
	mode  string
	first *java.JavaTypeVariable
}

func (v *readDirDamage) VisitIdentifier(id *java.Identifier, p any) java.J {
	id = v.GoVisitor.VisitIdentifier(id, p).(*java.Identifier)
	if id.Name != "entries" {
		return id
	}
	if v.first == nil {
		v.first = id.FieldType
	}
	copy := *id
	switch v.mode {
	case "collapsed":
		copy.FieldType = v.first
	case "missing":
		if _, ok := v.Cursor().Parent().Value().(*java.MethodInvocation); ok {
			copy.FieldType = nil
		}
	case "split":
		if _, ok := v.Cursor().Parent().Value().(*java.MethodInvocation); ok && id.FieldType != nil {
			binding := *id.FieldType
			copy.FieldType = &binding
		}
	case "inconsistent":
		if _, ok := v.Cursor().Parent().Value().(*java.MethodInvocation); ok {
			copy.Type = nil
		}
	}
	return &copy
}
func TestPreferOsReadDirHoldsIncompleteOrAmbiguousBindings(t *testing.T) {
	for _, mode := range []string{"missing", "inconsistent", "collapsed", "split"} {
		t.Run(mode, func(t *testing.T) {
			source := readDirSource(t, `package main;import "io/ioutil";func f(dir string)error{entries,err:=ioutil.ReadDir(dir);if err!=nil{return err};_=len(entries);{entries,_:=ioutil.ReadDir(dir);_=len(entries)};return nil}`)
			cu, err := parser.NewGoParser().Parse("main.go", source)
			require.NoError(t, err)
			damaged := visitor.Init(&readDirDamage{mode: mode}).Visit(cu, nil).(*golang.CompilationUnit)
			after, _ := applyReadDir(t, &simplification.PreferOsReadDir{}, damaged)
			require.Same(t, damaged, after)
			require.Equal(t, source, printer.Print(after))
		})
	}
}

func TestAuditReadDirMigrationIncludesIncompleteAttribution(t *testing.T) {
	// The argument's producer is unresolved, but the imported callee and its
	// result signature still resolve. The recipe preserves that argument exactly.
	source := readDirSource(t, `package main;import "io/ioutil";func f()error{entries,err:=ioutil.ReadDir(unresolved());if err!=nil{return err};_=len(entries);return nil}`)
	cu, err := parser.NewGoParser().Parse("main.go", source)
	require.NoError(t, err)
	after, ctx := applyReadDir(t, &simplification.AuditReadDirMigration{}, cu)
	require.Same(t, cu, after)
	value, _ := ctx.GetMessage(recipe.DataTableStoreKey)
	rows := value.(recipe.DataTableStore).GetRows(simplification.ReadDirMigrationTable.Descriptor().Name, "")
	require.Len(t, rows, 1)
	row := rows[0].(simplification.ReadDirMigrationRow)
	require.True(t, row.ResolvedCallee)
	require.True(t, row.Eligible)
	edited, _ := applyReadDir(t, &simplification.PreferOsReadDir{}, cu)
	require.Contains(t, printer.Print(edited), "os.ReadDir(unresolved())")
	missing := visitor.Init(&readDirMissingCallee{}).Visit(cu, nil).(*golang.CompilationUnit)
	held, ctx := applyReadDir(t, &simplification.AuditReadDirMigration{}, missing)
	require.Same(t, missing, held)
	value, _ = ctx.GetMessage(recipe.DataTableStoreKey)
	rows = value.(recipe.DataTableStore).GetRows(simplification.ReadDirMigrationTable.Descriptor().Name, "")
	require.Len(t, rows, 1)
	row = rows[0].(simplification.ReadDirMigrationRow)
	require.False(t, row.ResolvedCallee)
	require.False(t, row.Eligible)
	require.Contains(t, row.HoldReason, "callee")
	preserved, _ := applyReadDir(t, &simplification.PreferOsReadDir{}, missing)
	require.Same(t, missing, preserved)
}

type readDirMissingCallee struct{ visitor.GoVisitor }

func (v *readDirMissingCallee) VisitMethodInvocation(call *java.MethodInvocation, p any) java.J {
	call = v.GoVisitor.VisitMethodInvocation(call, p).(*java.MethodInvocation)
	if call.Name.Name == "ReadDir" {
		copy := *call
		copy.MethodType = nil
		return &copy
	}
	return call
}
