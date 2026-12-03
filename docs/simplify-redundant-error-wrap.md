# SimplifyRedundantErrorWrap

The automatic subset removes `fmt.Errorf("%w", constructor)` in direct return
expressions, where the current attributed tree resolves `constructor` to
`errors.New(message)` or `fmt.Errorf(...)`. Both constructors return a non-nil
`error` with immutable text and no user `Formatter`/`Error` callback on the result.
The constructor and its arguments remain in place, evaluated once in the same
order. Formatting callbacks inside an inner `fmt.Errorf` still run there. A chain
of eligible redundant wrappers collapses in one cycle.

Wrapper identity, dynamic type and removed `Unwrap` layers intentionally change.
Error nilness, text snapshots, argument effects and callback/panic behavior are
preserved. A non-nil guard on an arbitrary error does not prove these properties.
Local variables, custom constructors, inferred declarations, discarded calls,
`go` and `defer` statements remain unchanged. Standard-library aliases and dot
imports match only with a resolved method signature; names alone are insufficient.

`%w` acquired wrapping semantics in Go 1.13. The scanner requires a valid,
colocated `go.mod` whose minimum is at least 1.13. A valid omitted `go` directive
means 1.16 per the [Go module reference](https://go.dev/ref/mod#go-mod-file-go).
Missing, malformed, conflicting or noncanonical path evidence is held. An ancestor
module alone is deliberately insufficient in an incomplete source set: a missing
nested module cannot be ruled out. This bounds automatic edits to module-root Go
files. The host toolchain, filesystem and sibling packages supply no fallback.
As with other scanning recipes, module evidence describes the scan phase; run
module-changing recipes separately and rescan before this recipe. Operand safety
is always checked against the current edit tree, never a cached variable origin.

Block comments without line breaks are kept once, in order. Comments on a removed
closing wrapper move just inside the retained constructor's closing parenthesis.
Line-breaking comments on removed syntax are held to avoid Go semicolon insertion.
Comments on removed trailing commas, or closing comments that would cross a
retained trailing-comma comment, are held. A commented `fmt` import also holds
the conversion because unused-import cleanup can discard its comments.
Existing constructor types and reference attribution are retained; unused imports
are removed with the SDK import service. When fmt has no proved remaining use,
a dot import or multiple import declarations hold the conversion because the SDK
cannot safely remove that layout. Multiple fmt import bindings also hold the
conversion because package-level reference evidence cannot distinguish them.
Identifiers attributed to a fmt type or an indirectly bound fmt function also
hold cleanup: an inferred type does not establish a lexical import use. A shadowed
import qualifier is also held because fallback name matching cannot distinguish
the local binding. Successful
edits add no warning marker.

`org.openrewrite.golang.table.ErrorWrapHeldConversions` records `sourcePath`,
`expression` and `reason` for wrappers remaining after edits. Resolved calls with
other format strings and fake/unresolved calls do not produce rows. A context-local
audit set prevents duplicate rows across cycles; it contains no transformation
proof. Independent run contexts report their own rows.
