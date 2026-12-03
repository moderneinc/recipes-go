# Prefer slices.Sort

`PreferSlicesSort` modernizes compiler-attributed calls to `sort.Ints`,
`sort.Strings` and `sort.Float64s`. These helpers are supported APIs; this
recipe is cleanup, not a vulnerability repair or deprecation migration.

The nearest supplied `go.mod` must declare Go 1.21 or later, when `slices`
entered the standard library. A nested module owns its files even when its
version is absent or older. Unknown versions and generated, vendor and
`testdata` files remain unchanged. The recipe does not upgrade a module's
minimum Go version.

Arguments, their comments and their evaluation count are preserved. Untyped
`nil`, including parenthesized forms, gains an explicit slice type argument
because generic inference cannot infer it. Named slice types retain generic
inference. The replacement carries fresh compiler-derived method attribution.

Aliased `sort` imports are supported. An existing unshadowed `slices` alias is
reused, otherwise a fresh qualifier avoids identifiers already in the file.
Dot imports and a visibly shadowed existing `slices` qualifier are held.
Function values and other `sort` calls stay unchanged, retaining their import.
A file with no supported call is returned unchanged.

Tests cover minimum versions, real nested paths, nil syntax, typed receivers,
import aliases and collisions, comments, generated sources, attribution,
input immutability and repeated/parallel execution. Corpus runs validate
both native sources and persisted LSTs; consumer compiler/test results must
be reported separately from parsing and recipe tests.
