# PreferStrconvItoa

Converts an attributed standard-library `fmt.Sprintf("%d", value)` call only
when the current package source and the operand's LST attribution agree that
`value` is an actual builtin `int`, or an untyped integer/rune constant. Widths
other than `int`, named types, formatting methods, interfaces, generic values,
floats, complex values, and pointer values are held. No numeric cast is added.

The published rewrite-go v0.0.43 SDK distinguishes integer widths but erases
pointer layers. A private scanner therefore collects the current LST source,
checks the supplied package declarations with `go/types`, and associates each
proof with the original call's ID and source. This preserves lexical bindings,
source pointer shapes, aliases and constant kinds. Replacement calls are built
with a standard-library template and retain their `Itoa(int) string` attribution.

Import names are reused, never assumed free. An existing unshadowed `strconv`
import is preferred. Otherwise, only a file whose every reference to `fmt` is
converted can exchange its import for `strconv`, preserving the old qualifier:

```go
import fmt "strconv"
func render(n int) string { return fmt.Itoa(n) }
```

Files that still need `fmt`, have blank/dot `strconv` imports, or have unsafe
import/comment layout are held. A retained argument is evaluated once. Comments
on removed call syntax are held rather than dropped. Second cycles leave the
tree unchanged. Held candidates are recorded once per execution context in
`org.openrewrite.golang.table.ItoaHeldConversions` (`sourcePath`, `expression`,
`reason`); successful conversions and unrelated formats add no held row.

The source recheck requires the package's declarations. Unknown/duplicate source
paths, partial attribution, unresolved imports or missing referenced declarations
prevent proof. The SDK has no package-file inventory: a successful recheck does
**not** certify that an unreferenced sibling was not omitted. In particular, a
missing sibling can hide an alias of the builtin `int` name. A trustworthy
complete-package input boundary remains necessary for declaration-based proofs;
this repair must not be treated as independently ready without settling that
boundary.

The matching tests include native compilation of both the original programs and
the actual generated output, output comparisons for positive conversions,
attribution assertions, audit deduplication and second-cycle identity checks.
