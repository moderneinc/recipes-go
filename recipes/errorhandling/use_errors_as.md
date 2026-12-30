# UseErrorsAs

`org.openrewrite.golang.codequality.UseErrorsAs` deliberately extends direct
error assertions to wrapped errors and custom `As` methods. For example:

```go
if e, ok := err.(*MyError); ok {
    use(e, ok)
}
```

becomes:

```go
{
    var e *MyError
    if ok := errors.As(err, &e); ok {
        use(e, ok)
    }
}
```

The enclosing block confines `e`; the if retains `ok`, its original condition,
branches and references. The operand is evaluated once. A target with the same
name as the operand is held to preserve lookup before the new binding.

The scan requires an actual, valid nearest owning `go.mod` supporting Go 1.13.
A valid module without a `go` directive has the implicit Go 1.16 minimum. Missing,
malformed, conflicting or untrusted module/path evidence holds the candidate;
a modern parent never overrides an older or malformed nested module.

Only resolved error operands and attributed target bindings are rewritten.
Interface targets need not have an `Error` method; concrete targets must prove
that method set. Generics, blanks, non-identifier operands, alternate conditions,
labels, direct else-if assertions and comments inside the replaced initializer
are conservatively held. Leading, condition, branch and trailing comments remain.

The scan proves the default `errors` qualifier across all supplied files in the
same directory, including build variants. Shadowing, conflicting imports, dot
imports, non-default `errors` aliases, unparsed Go files and conflicting source
evidence hold candidates. This intentionally also holds some safe independent
scopes; files absent from the run provide no package evidence.

`org.openrewrite.golang.table.ErrorsAsHeldAssertions` records `sourcePath`, the
original comma-ok `assertion`, and the first unmet proof/unsupported `reason`.
It emits one row per held candidate across cycles in the same execution context,
none for successful conversions or assertions on known non-error operands.
No source markers or speculative imports are added to held candidates.

The native regression suite runs 43 independent complete programs before and
after the real scan/edit/after-visit lifecycle, checking compilation, behavior,
idempotence and pointer identity. Wrapped/custom-As output changes are expected.
Additional tests cover module/import proof, held rows, comments and compiler
reparse/chaining attribution. Run `go test ./tests/errorhandling -run TestUseErrorsAs`.
