# Directory-entry migration safety

`org.openrewrite.golang.codequality.PreferOsReadDir` replaces resolved `io/ioutil.ReadDir` calls with `os.ReadDir` when the source proves a compatible result use. `AuditReadDirMigration` reports the same decisions without editing source or adding markers. The audit also reports unresolved `ReadDir` selectors on a qualifier attributed to the imported `io/ioutil` package; they never authorize an edit.

The previous recipe only checked an explicit FileInfo return or declaration context. In GitHub Skeema, it changed a short declaration whose range value subsequently called `Mode()` and was reassigned from `os.Lstat`. The original `fs` package compiles; that output fails because `DirEntry` has no `Mode` and does not accept a `FileInfo` assignment. CodeQL sync-tool also passes a range value to a FileInfo consumer. Those calls remain intact.

## Transformation conditions

The nearest loaded go.mod must declare Go 1.16 or newer within major version 1. An absent or older go directive holds the call; a newer toolchain directive does not raise the module's minimum. Vendored code is held. The recipe does not raise module versions.

The call must initialize a fresh, attributed two-variable short declaration. An immediately following error check must return on failure before observing the entries. The result may be discarded, passed to the actual builtin `len`, indexed for `Name`/`IsDir`, or ranged over with fresh variables. Every entry use must be a resolved `FileInfo.Name`/`IsDir` call or a discard. Other metadata methods, result or entry escapes, aliases, writes, nil/capacity observations, reused range variables and incomplete binding coverage hold the complete call. Unrecognized declaration or control-flow shapes are reported for further migration work.

A resolved callee signature is sufficient even when its argument producer is unavailable in a partial LST: the argument expression is preserved exactly, with its evaluation count and nested edits. An unresolved callee never authorizes migration. Existing `os` import aliases are reused, a new import receives an unused qualifier if needed, and a shadowed existing qualifier holds the call. The scanner inventories top-level declarations in every loaded file of the same directory and package before choosing that qualifier, including same-package tests. Sibling imports, local variables, receiver methods, other packages and other directories do not reserve package names.

The editor updates the result and range-variable bindings, all their attributed references, indexed element types, `len` signatures and entry method signatures. It clones type objects rather than mutating shared input metadata. Compiler-oracle tests compare the result with a fresh parse, including captures and binding partitions. Missing, inconsistent, split or collapsed local bindings hold the call.

`DirEntry` deliberately avoids or defers metadata queries compared with `FileInfo`. These guards preserve the source-visible operations being used and prevent observed partial error results; they do not establish equivalence under concurrent filesystem mutation or every filesystem metadata error. Error details can also differ on a stable filesystem: for a regular file supplied as a directory, the native control observes `PathError.Op` change from `readdirent` to `open`. Returning the error immediately does not preserve its exact text or operation. Applications relying on these effects or exact error details need separate review.

## SDK requirement

The dependency is pinned to public commit `41aa2c04f47f` (`v0.0.44-0.20261202142829-41aa2c04f47f`) from [the constant-binding contribution](https://github.com/openrewrite/rewrite/pull/10236), rebased onto main `6a30d814b`, without a local replacement or Go workspace. It includes [the upstream closure variable identity fix](https://github.com/openrewrite/rewrite/pull/9948). Released SDK 0.0.43 splits a captured variable's binding by enclosing method; the actual fresh-compiler test fails against that SDK. A separate compatibility witness confirms that the new recipe holds its split capture without edits. This SDK also retains the constant-binding metadata used by [the TLS repair](https://github.com/moderneinc/recipes-go/pull/122), so both recipe drafts select the same feature-complete SDK. The public module archive contains 593 files, all byte-identical to the source checkout and to the Go module tree already verified in the joint corpus run. The shared AWS format-string helper now recognizes `Final` constant bindings instead of treating every non-null binding as a variable; its existing constant-format regression demonstrates why this compatibility change is needed. No upstream tag or release was created.

## Verification on 2026-12-02

- Default Go suite: 1,382 passing test events, 29 gated skips. The explicit attribution and no-change-pointer sweeps pass.
- Canonical `./gradlew build` passes. The optional sweep runs all 280 registered recipes on 19 pinned upstream repositories: 1,372 files parse, 11 are constrained, and no parser or recipe problems occur.
- Native GitHub corpus: all 11,674 tracked Go files in the 39 currently indexed Go repositories round trip; 71 go.mod files are scanned. Every preview reparses, matches fresh compiler attribution and is idempotent. Report-only runs preserve input pointers and source. The native corpus uses the standard-library importer rather than a fully resolved project dependency graph.
- The native audit finds 19 calls: 12 first-party calls across two repositories and seven vendored calls. Five first-party calls in three files of CodeQL sync-tool are eligible. The seven first-party holds cover two old-module calls, one FileInfo metadata consumer, one escaping entry and three unsupported error-handling shapes. Source files are not edited by this verification.
- The exact three-file CodeQL preview and the original both pass `go build ./...` and `go test ./...`. The original Skeema `fs` package builds and the fixed recipe leaves it unchanged. The CLI reports no supported Go build tool for these repositories, so the native Go commands are used explicitly.
- Five controlled filesystem programs preserve output and successful exits: four migrate (names/type, missing directory, argument evaluation count and capture) and one metadata consumer is held. They run in isolated temporary directories under declared module Go 1.16.

The original catalog recipe was also run in Moderne over a saved search containing all 39 Go repositories. It changed five files in two repositories without recipe execution errors, including the demonstrated invalid migrations. Consumer changesets remain undelivered.

## References

- [io/ioutil.ReadDir and its migration notes](https://pkg.go.dev/io/ioutil#ReadDir)
- [os.ReadDir](https://pkg.go.dev/os#ReadDir)

## Committed module and existing tenant LSTs

Go recipes are installed from their committed module; the JVM source-project override does not discover the native Go recipes:

```sh
mod config recipes go install github.com/moderneinc/recipes-go@6410bbf
mod run . --recipe org.openrewrite.golang.codequality.AuditReadDirMigration
mod study . --last-recipe-run --data-table 'AuditReadDirMigration$Findings'
mod run . --recipe org.openrewrite.golang.codequality.PreferOsReadDir --parallel=3
```

The committed audit run `20261202133424-1vhWG` covers the 83-repository source working set and reports 12 first-party calls in two repositories, with five eligible. Every decision matches the fresh native first-party audit. The committed repair run `20261202133831-eMEVI` succeeds over all 83 repositories and changes exactly three files in one repository. Its output is byte-identical to the native preview whose full consumer build and tests passed. Those patches remain unapplied.

The native evidence is remotely verified on the [source changeset](https://dev.moderne.io/results/ALL%2FMajor%20Tech%20Companies%2FGitHub/20261202072527-NshQN): `io.moderne.GoReadDirCorpus` has 39 repository profiles totaling 11,674 parsed files and 71 modules; `io.moderne.GoReadDirMigration` has 19 decision rows across four repositories, including the seven vendor calls absent from the installed-LST results. Neither table represents consumer delivery.


## Shared public SDK verification

With `GOWORK=off`, the canonical `./gradlew build` passes 1,382 test/subtest
events with 29 gated skips. Both required attribution and no-change identity
gates pass. The sweep of all 280 registered recipes over 19 pinned upstream
repositories has 1,372 successful parses, 11 build-constrained files and zero
failures. Dependency inspection confirms the downloaded module cache directory
and no replacement. The TLS and ReadDir drafts have identical `go.mod` and
`go.sum` files, so neither draft's dependency update drops the other's SDK fix.

## Expanded verification on 2026-12-03

A two-file compiler counterexample exposed a missing import guard: a sibling
package variable named `os` makes an added unaliased `os` import illegal. The
scanner now reserves sibling package declarations when choosing `os`,
`rewriteos`, or a numbered alias. Fourteen whole-package compiler cases exercise
variables, constants, functions, types, grouped declarations and same-package
tests, plus controls for unrelated scopes. Both scan orders compile before and
after transformation, preserve input trees, and are idempotent. Nine cases fail
compilation on the previous source; all fourteen pass with this fix.

The requested compile and check commands and the canonical `./gradlew build`
pass. The expanded native corpus scans all sibling files before editing.
All 16,623 tracked Go files in 41 repositories round trip, with 73 modules
scanned (42 profiles include one repository with no Go files). The audit finds
20 calls: five eligible calls in three CodeQL files and fifteen holds. All
three previews are byte-identical to the previously built and tested consumer
outputs; attribution, idempotence and input-identity checks have zero failures.
After retaining the independent review regressions and the type-shadowing controls,
the recipe suite reports 1,452 passing test/subtest events and 29 gated skips.

Existing imports are also held when a local type declaration, type alias or
type parameter shadows their qualifier. Four native compiler regressions fail
before that guard and pass afterward; generic function and receiver type-parameter controls also hold.
The independent review regressions from [Parker's original report](https://github.com/moderneinc/recipes-go/blob/b31921d/docs/reviews/parker-pr124-9450fbe.md)
are retained in the suite, including native filesystem and sibling-package controls.
