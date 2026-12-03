# PreferStrconvItoa

Converts an attributed standard-library `fmt.Sprintf("%d", value)` call only
when file-local source evidence and the operand's original LST attribution agree
on an actual builtin `int`, or an untyped integer/rune constant. No cast is added.

The supported value proof is deliberately narrow:

- Integer/rune literals and arithmetic over proven operands.
- Same-file constants with explicit untyped initializers, and variables whose
  types are inferred from proven initializers (`n := 7`, `var n = 7`). References
  follow lexical object identity, including chains of these declarations.
- Explicitly imported, non-generic functions with a single builtin `int` result,
  such as `strings.Count`. Their file-scoped import bindings cannot be replaced
  by an omitted sibling's package-level declarations in a valid Go package.

Parameters, explicitly typed constants/variables, type aliases, local calls,
fields, indexing, dereferences, conversions, and builtin calls such as `len`,
`cap` or `new` are held. So are implicit constant initializers and `iota`.
Widths other than `int`, named types, formatting methods, interfaces, generics,
floats, complex values and pointers are held. Some safe code is intentionally
left unchanged, including ordinary `int` parameters.

The published rewrite-go v0.0.43 SDK erases pointer layers and has no complete
package-file inventory. A successful `go/types` recheck, an LST type named `int`,
or the absence of partial-attribution markers does not prove builtin identity:
an unseen sibling can shadow any predeclared type or function. The scanner
therefore checks each file independently and requires the value proof above.
It never borrows sibling declarations, even when supplied, so stale sibling
snapshots cannot authorize edits. The edited file must still match its scan
snapshot. Unknown/duplicate paths, partial attribution, unresolved imports and
missing referenced declarations also prevent proof. This is a conservative
subset, not a requirement that callers certify complete package input.

Import names are reused, never assumed free. An existing unshadowed `strconv`
import is preferred. Otherwise, only a file whose every reference to `fmt` is
converted can exchange its import for `strconv`, preserving the old qualifier:

```go
import fmt "strconv"
func render() string {
    n := 7
    return fmt.Itoa(n)
}
```

Files that still need `fmt`, have blank/dot `strconv` imports, or have unsafe
import/comment layout are held. Arguments are retained and evaluated once.
Comments on removed syntax are held rather than dropped. Replacement calls
come from the stdlib template and retain `Itoa(int) string` attribution.
Second cycles preserve tree identity. Held candidates are recorded once per
execution context in `org.openrewrite.golang.table.ItoaHeldConversions`
(`sourcePath`, `expression`, `reason`); successes and unrelated formats add no row.
Files under `testdata` containing analyzer `want` expectations are held so that
cleanup does not erase their intentional diagnostic examples. The guard follows
analysistest's `want` prefix rule for line and block comments, including offsets,
adjacent patterns and comment-on-comment expectations.

Tests compile and run complete native originals and actual generated outputs,
including complete original attribution followed by subset recipe input,
changed siblings in both editing orders, positive controls under shadowed
builtin names, attribution, audit reasons and repeat-cycle identity checks.
