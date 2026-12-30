/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package performance

import (
	"go/ast"
	"go/constant"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"path"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
)

// This private proof is rebuilt from the CURRENT LST, never from files on disk.
// go/types supplies lexical object identity and the pointer/alias/constant
// distinctions missing from the SDK's JavaType representation. It does not
// generate replacement nodes. The source MethodMatcher must also agree, and
// each proof is associated with the original LST call, not its spelling alone.
// A successful recheck is NOT proof of complete package input. Each file is
// checked alone, and value proofs must be independent of omitted siblings and
// of names from the universe scope (which an unseen sibling can shadow).
type itoaEvidence struct {
	files   map[string]*itoaSource
	plans   map[uuid.UUID]itoaPlan
	unknown bool
}
type itoaSource struct {
	path, pkg, text string
	calls           []itoaCall
	incomplete      bool
}
type itoaCall struct {
	id                    uuid.UUID
	text                  string
	intType, constantType bool
}
type itoaPlan struct{ qualifier, reason string }

func (e *itoaEvidence) add(cu *golang.CompilationUnit) *itoaSource {
	if cu.SourcePath == "" || path.Clean(cu.SourcePath) != cu.SourcePath ||
		strings.Contains(cu.SourcePath, "\\") || !strings.HasSuffix(cu.SourcePath, ".go") ||
		cu.PackageDecl == nil || cu.PackageDecl.Element == nil {
		e.unknown = true
		return nil
	}
	if _, exists := e.files[cu.SourcePath]; exists {
		e.unknown = true
		return nil
	}
	f := &itoaSource{path: cu.SourcePath, pkg: cu.PackageDecl.Element.Name, text: printer.Print(cu)}
	for _, mark := range cu.Markers.Entries() {
		switch mark.(type) {
		case golang.PartialTypeAttribution, *golang.PartialTypeAttribution:
			f.incomplete = true
		}
	}
	e.files[cu.SourcePath] = f
	return f
}

func (e *itoaEvidence) resolve() {
	for _, f := range e.files {
		for _, c := range f.calls {
			e.plans[c.id] = itoaPlan{reason: "Incomplete or unresolved file-local source evidence"}
		}
		if !e.unknown && !f.incomplete && len(f.calls) > 0 {
			e.resolveSource(f)
		}
	}
}

// Never borrow a sibling declaration: its source can change after scanning,
// even if the edited file's snapshot still matches, and editor order is unknown.
func (e *itoaEvidence) resolveSource(f *itoaSource) {
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, f.path, f.text, parser.ParseComments)
	if err != nil {
		return
	}
	if strings.Contains("/"+f.path, "/testdata/") {
		for _, group := range parsed.Comments {
			for _, comment := range group.List {
				text := strings.TrimPrefix(comment.Text, "//")
				if text == comment.Text {
					text = strings.TrimSuffix(strings.TrimPrefix(text, "/*"), "*/")
				}
				if i := strings.Index(text, "// want"); i >= 0 {
					text = text[i+len("// "):]
				}
				// Match analysistest's prefix rule, including offsets and adjacent patterns.
				if strings.HasPrefix(strings.TrimSpace(text), "want") {
					for _, call := range f.calls {
						e.plans[call.id] = itoaPlan{reason: "Analyzer testdata contains want expectations for intentional diagnostic examples"}
					}
					return
				}
			}
		}
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{}, Defs: map[*ast.Ident]types.Object{}, Scopes: map[ast.Node]*types.Scope{}}
	cfg := types.Config{Importer: importer.Default(), Error: func(error) {}}
	if _, err := cfg.Check("itoa/evidence/"+f.pkg, fset, []*ast.File{parsed}, info); err != nil {
		return
	}
	e.resolveFile(f, parsed, fset, info)
}

func (e *itoaEvidence) resolveFile(f *itoaSource, tree *ast.File, fset *token.FileSet, info *types.Info) {
	var calls []*ast.CallExpr
	// The LST visitor records calls after their children. Mirror that order,
	// including nested closures, and require an exact one-to-one source match.
	var stack []ast.Node
	ast.Inspect(tree, func(n ast.Node) bool {
		if n != nil {
			stack = append(stack, n)
			return true
		}
		n = stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) != 2 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		fn, ok := info.Uses[sel.Sel].(*types.Func)
		if !ok || fn.Pkg() == nil || fn.Pkg().Path() != "fmt" || fn.Name() != "Sprintf" {
			return true
		}
		lit, ok := call.Args[0].(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		format, err := strconv.Unquote(lit.Value)
		if err == nil && format == "%d" {
			calls = append(calls, call)
		}
		return true
	})
	if len(calls) != len(f.calls) {
		return
	}
	for i, call := range calls {
		start, end := fset.Position(call.Pos()).Offset, fset.Position(call.End()).Offset
		if f.text[start:end] != f.calls[i].text {
			return
		}
	}
	proof := newItoaValueProof(tree, info)
	for i, call := range calls {
		plan := itoaPlan{qualifier: "strconv"}
		switch {
		case call.Ellipsis.IsValid():
			plan.reason = "Variadic expansion is not one int value"
		case !f.calls[i].intType && !(f.calls[i].constantType && itoaUntypedInteger(call.Args[1], info)):
			plan.reason = "Source value proof does not agree with the LST operand attribution"
		case !itoaIntValue(call.Args[1], info):
			plan.reason = "Value is not proven to be builtin int or an untyped integer/rune constant"
		case !proof.stable(call.Args[1]):
			plan.reason = "Value depends on a typed declaration, builtin name, or unsupported expression; omitted siblings may change its type"
		case itoaUnsafeImportLayout(tree, f.text, fset):
			plan.reason = "Import layout cannot be safely edited"
		case itoaDiscardedComments(tree, call):
			plan.reason = "Comments on removed format or call syntax must be retained"
		}
		e.plans[f.calls[i].id] = plan
	}
	// Introducing a package-level import name is unsafe when a sibling may have
	// been omitted. Reuse an already bound import name instead. A fmt-to-strconv
	// import swap is possible only if every use of fmt in this file is converted.
	replaceFmt := len(calls) > 0
	uses := 0
	var fmtPackage *types.PkgName
	for id, obj := range info.Uses {
		if id.Pos() < tree.Pos() || id.End() > tree.End() {
			continue
		}
		if pkg, ok := obj.(*types.PkgName); ok && pkg.Imported().Path() == "fmt" {
			uses++
			if fmtPackage != nil && fmtPackage != pkg {
				replaceFmt = false
			}
			fmtPackage = pkg
		}
	}
	for _, c := range f.calls {
		if e.plans[c.id].reason != "" {
			replaceFmt = false
		}
	}
	replaceFmt = replaceFmt && uses == len(calls) && fmtPackage != nil && !itoaImportComments(tree)
	for i, call := range calls {
		plan := e.plans[f.calls[i].id]
		if plan.reason != "" {
			continue
		}
		qualifier, reason := itoaImportBinding(tree, call, info)
		if reason == "No existing strconv import" {
			if replaceFmt {
				qualifier, reason = fmtPackage.Name(), ""
			} else {
				reason = "No existing strconv import and fmt import cannot be replaced completely"
			}
		}
		plan.qualifier, plan.reason = qualifier, reason
		e.plans[f.calls[i].id] = plan
	}
}

// This deliberately small proof never accepts a type by its spelling. Only
// integer/rune syntax, untyped constants and inferred variables rooted in that
// syntax are admitted, together with explicitly imported functions returning
// builtin int. Inferred variables keep their type across later assignments.
// Explicit type syntax, parameters, fields, indexing, dereferences, conversions,
// universe objects (including len/cap/new/iota), and local calls are held.
// Object identity keeps a same-spelled local from borrowing another initializer.
type itoaValueProof struct {
	info         *types.Info
	initializers map[types.Object]ast.Expr
	visiting     map[types.Object]bool
}

func newItoaValueProof(file *ast.File, info *types.Info) *itoaValueProof {
	p := &itoaValueProof{info: info, initializers: map[types.Object]ast.Expr{}, visiting: map[types.Object]bool{}}
	ast.Inspect(file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.ValueSpec:
			if x.Type == nil && len(x.Names) == len(x.Values) {
				for i, id := range x.Names {
					if obj := info.Defs[id]; obj != nil {
						p.initializers[obj] = x.Values[i]
					}
				}
			}
		case *ast.AssignStmt:
			if x.Tok == token.DEFINE && len(x.Lhs) == len(x.Rhs) {
				for i, lhs := range x.Lhs {
					if id, ok := lhs.(*ast.Ident); ok {
						if obj := info.Defs[id]; obj != nil {
							p.initializers[obj] = x.Rhs[i]
						}
					}
				}
			}
		}
		return true
	})
	return p
}

func (p *itoaValueProof) stable(expr ast.Expr) bool {
	switch x := expr.(type) {
	case *ast.BasicLit:
		return x.Kind == token.INT || x.Kind == token.CHAR
	case *ast.ParenExpr:
		return p.stable(x.X)
	case *ast.UnaryExpr:
		return (x.Op == token.ADD || x.Op == token.SUB || x.Op == token.XOR) && p.stable(x.X)
	case *ast.BinaryExpr:
		return p.stable(x.X) && p.stable(x.Y)
	case *ast.Ident:
		obj := p.info.Uses[x]
		init := p.initializers[obj]
		if init == nil || p.visiting[obj] {
			return false
		}
		p.visiting[obj] = true
		ok := p.stable(init)
		delete(p.visiting, obj)
		return ok
	case *ast.CallExpr:
		// Imported package bindings are file-scoped. Unlike a predeclared
		// function name, an omitted package-level declaration cannot replace
		// this binding in a valid original package. Arguments do not affect a
		// non-generic function's fixed int result type.
		sel, ok := x.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok {
			return false
		}
		pkg, ok := p.info.Uses[id].(*types.PkgName)
		if !ok {
			return false
		}
		fn, ok := p.info.Uses[sel.Sel].(*types.Func)
		if !ok || fn.Pkg() != pkg.Imported() {
			return false
		}
		sig, ok := fn.Type().(*types.Signature)
		return ok && sig.Recv() == nil && sig.TypeParams().Len() == 0 && sig.Results().Len() == 1 &&
			types.Identical(types.Unalias(sig.Results().At(0).Type()), types.Typ[types.Int])
	}
	return false
}

func itoaIntValue(expr ast.Expr, info *types.Info) bool {
	tv, ok := info.Types[expr]
	if !ok || tv.Type == nil {
		return false
	}
	if types.Identical(types.Unalias(tv.Type), types.Typ[types.Int]) {
		return true
	}
	// Passing an untyped rune to fmt's interface parameter defaults it to int32.
	// Its integer value is still accepted by Itoa. Do not admit typed constants
	// or integral floating/complex constants merely because their value is whole.
	return tv.Value != nil && tv.Value.Kind() == constant.Int && itoaUntypedInteger(expr, info)
}
func itoaUntypedInteger(expr ast.Expr, info *types.Info) bool {
	switch x := expr.(type) {
	case *ast.BasicLit:
		return x.Kind == token.INT || x.Kind == token.CHAR
	case *ast.ParenExpr:
		return itoaUntypedInteger(x.X, info)
	case *ast.UnaryExpr:
		return itoaUntypedInteger(x.X, info)
	case *ast.BinaryExpr:
		return itoaUntypedInteger(x.X, info) && itoaUntypedInteger(x.Y, info)
	case *ast.Ident:
		c, ok := info.Uses[x].(*types.Const)
		if !ok {
			return false
		}
		b, ok := c.Type().(*types.Basic)
		return ok && (b.Kind() == types.UntypedInt || b.Kind() == types.UntypedRune)
	}
	return false
}

func itoaImportBinding(file *ast.File, call *ast.CallExpr, info *types.Info) (string, string) {
	qualifier := "strconv"
	var existing *types.PkgName
	for _, imp := range file.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		if p != "strconv" {
			continue
		}
		if imp.Name != nil {
			qualifier = imp.Name.Name
			existing, _ = info.Defs[imp.Name].(*types.PkgName)
		}
		if qualifier == "_" || qualifier == "." {
			return "", "Blank or dot strconv import"
		}
		// For implicit imports, the package object is in the file scope.
		if existing == nil {
			existing, _ = info.Scopes[file].Lookup(qualifier).(*types.PkgName)
		}
	}
	scope := info.Scopes[file].Innermost(call.Pos())
	if scope == nil {
		return "", "Unknown lexical scope for strconv"
	}
	_, bound := scope.LookupParent(qualifier, call.Pos())
	if existing != nil {
		if bound != existing {
			return "", "strconv import qualifier is shadowed"
		}
		return qualifier, ""
	}
	return "", "No existing strconv import"
}

func itoaDiscardedComments(file *ast.File, call *ast.CallExpr) bool {
	for _, group := range file.Comments {
		for _, c := range group.List {
			if c.Pos() > call.Pos() && c.End() < call.End() &&
				!(c.Pos() >= call.Args[1].Pos() && c.End() <= call.Args[1].End()) {
				return true
			}
		}
	}
	return false
}

type itoaHeldRow struct{ SourcePath, Expression, Reason string }

var itoaHeldTable = recipe.NewDataTable[itoaHeldRow](
	"org.openrewrite.golang.table.ItoaHeldConversions", "Held integer formatting conversions",
	"Exact decimal fmt.Sprintf calls whose value or binding cannot be safely converted to strconv.Itoa.",
	[]recipe.ColumnDescriptor{
		{Name: "sourcePath", DisplayName: "Source path", Description: "File containing the call.", Type: "String"},
		{Name: "expression", DisplayName: "Expression", Description: "The held formatting call.", Type: "String"},
		{Name: "reason", DisplayName: "Reason", Description: "The missing safety proof.", Type: "String"},
	},
)

func itoaRecordHeld(p any, id uuid.UUID, source, expr, reason string) {
	ctx, ok := p.(*recipe.ExecutionContext)
	if !ok {
		return
	}
	key := "org.openrewrite.golang.ItoaHeldConversions/" + id.String()
	if _, exists := ctx.GetMessage(key); exists {
		return
	}
	ctx.PutMessage(key, true)
	itoaHeldTable.InsertRow(ctx, itoaHeldRow{SourcePath: source, Expression: expr, Reason: reason})
}

// AddImport cannot safely expand a single import followed by a declaration on
// the same physical line. Hold that layout rather than dropping its semicolon.
func itoaUnsafeImportLayout(file *ast.File, source string, fset *token.FileSet) bool {
	for i, decl := range file.Decls {
		imp, ok := decl.(*ast.GenDecl)
		if !ok || imp.Tok != token.IMPORT || i+1 == len(file.Decls) {
			continue
		}
		start, end := fset.Position(imp.End()).Offset, fset.Position(file.Decls[i+1].Pos()).Offset
		if !strings.Contains(source[start:end], "\n") {
			return true
		}
	}
	return false
}

func itoaImportComments(file *ast.File) bool {
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.IMPORT {
			continue
		}
		if gd.Doc != nil {
			return true
		}
		for _, spec := range gd.Specs {
			imp := spec.(*ast.ImportSpec)
			if imp.Doc != nil || imp.Comment != nil {
				return true
			}
		}
	}
	return false
}
