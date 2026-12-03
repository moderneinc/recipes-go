# Min/max builtin migration

`PreferMinMaxBuiltin` replaces resolved `math.Min` and `math.Max` calls only where the loaded tree establishes an equivalent builtin expression. `AuditMinMaxMigration` reports the same decisions without changing source. Both expose `MinMaxMigrationDecisions` with the original call, nearest module Go version, eligibility and the primary hold reason.

Go's [math.Min](https://pkg.go.dev/math#Min) and [math.Max](https://pkg.go.dev/math#Max) differ from the [builtins](https://go.dev/ref/spec#Min_and_max) when NaN meets negative or positive infinity, respectively. One provably finite argument excludes that difference. The recipe recognizes numeric constants and integer-to-float64 conversions; it does not infer ranges through arbitrary arithmetic or other functions.

A call also needs a nonconstant float64 argument. Replacing two constants can change the result's default type or turn a runtime conversion into an invalid constant conversion. The recipe preserves these calls, even when their numerical result looks equal. It retains argument trees and updates the callee's type to the builtin signature.

The nearest loaded go.mod must declare Go 1.21 or later. Generated, vendor, testdata and files with Go version build constraints are held. Builtin-name checks conservatively include all names in the file and declarations in every loaded sibling package file; a complete source set is needed to detect sibling declarations. Dot imports, comments within the removed qualifier, and calls whose result is discarded are held. The report covers typed calls, so unresolved calls are not a complete usage inventory.

Verification includes source round trips, module and binding guards, audit/edit agreement, fresh compiler attribution and repeat-run stability. Native before/after controls compare NaN classes and the bit patterns of finite values, infinities and signed zero on Go 1.21 and the current compiler. The bounded GitHub corpus produced four replacements in three files; the other calls were held. This is preview evidence, not application-suite verification or delivery.
