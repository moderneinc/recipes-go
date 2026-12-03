# Independent review of PR124

**Verdict: BLOCKED at `9450fbea4af76f84b3ee711f9f654e66864ad964`.**

Parker reviewed [PR124](https://github.com/moderneinc/recipes-go/pull/124)
against its actual main merge base
`5dccf8c8333970f8a0f6b13a1b6a624f95cc04ab` on 2026-12-03.
This artifact adds tests and this report only. It does not change production code.

## P2: new import can collide with a sibling package declaration

[`readDirQualifier`](https://github.com/moderneinc/recipes-go/blob/9450fbea4af76f84b3ee711f9f654e66864ad964/recipes/simplification/read_dir_migration.go#L455-L462)
chooses a new qualifier using identifiers in the edited compilation unit only.
The scanning accumulator collects go.mod versions, but no package declarations
from sibling files. A package-level `os` variable, function, type or constant in
another file therefore does not prevent the recipe from adding `import "os"`.

Minimal valid input, with `go 1.16` in go.mod:

```go
// a.go
package p

import "io/ioutil"

func f(dir string) error {
    entries, err := ioutil.ReadDir(dir)
    if err != nil {
        return err
    }
    _ = len(entries)
    return nil
}
```

```go
// b.go
package p

var os = 1
```

The original passes native `go test ./...`. Even when **both compilation units
are scanned**, the audit reports `ResolvedCallee:true`, `ModuleGoVersion:1.16`,
`CompatibleUses:1`, `Eligible:true`, and no hold reason. The editor changes the
call to `os.ReadDir` and replaces the import with `"os"`. Native compilation then
fails:

```text
os already declared through import of package os ("os")
    other declaration of os
```

All four declaration forms reproduce. `TestParkerReadDirSiblingDeclaration`
asserts that each original and each generated package compiles; its four after
assertions intentionally fail on the reviewed head. This is a source-level
compile failure, independent of filesystem races or metadata behavior.

The merge-base implementation also unconditionally adds an unaliased `os`
import. This is an **inherited transformation safety gap**, not a claim that
PR124 first introduced this compile failure. The new audit additionally gives
these unsafe transformations an eligibility approval. It remains a blocker for
the result/use/import safety claim being reviewed.

The production owner should include same-package declarations from sibling
files in qualifier selection, or hold the call when import safety cannot be
proved. Check the fallback names (`rewriteos`, `rewriteos2`, etc.) too. Keep
package and module boundaries distinct. No production fix is included here.

## API limitations, separately from the compile blocker

The native filesystem test executes the actual generated program and original
against the same isolated fixture, with Go 1.25.0 on Linux/arm64:

| Fixture | Observed result |
| --- | --- |
| Sorted files, directory, directory symlink and broken symlink | Identical names/order/IsDir results; argument evaluated once |
| Empty directory | Identical zero length and nil error |
| Missing path | Identical open error and single argument evaluation |
| Regular file used as directory | Both fail, but PathError.Op changes from `readdirent` to `open` |
| Directory readable but not searchable (0400, non-root) | ioutil returns an lstat permission error; os returns the entry successfully |

The last case is within the documented deferred-metadata error limitation; it
is not another source-level blocker. The regular-file case is an additional
documentation limitation: error details can differ on a stable filesystem even
without an entry-metadata query or concurrent mutation. Returning the error
through an immediate guard does not preserve its exact text or PathError.Op.
The review test records that difference explicitly instead of claiming general
error equivalence. The permission test skips for root, but did run here.

## Independent validation

Environment: Moderne CLI **4.14.4**, `GOWORK=off`,
`GOTOOLCHAIN=go1.25.0`. `go list -m -json` selected the downloaded public SDK
`v0.0.44-0.20261202142829-41aa2c04f47f`, with no `Replace` and no SDK checkout or
workspace override. SDK module sum:
`h1:Bm7f+jIZXQaHl/GZW6iQMVw7yNvAdp3nWT73143rpx4=`.

Parker independently executed the following, rather than adopting previous
root evidence:

- CLI-generated Gradle compile (`testClasses`) and check commands: exit 0.
  The check actually ran `codeQualityBuild` and `codeQualityTest`.
- Native `go build ./...`: exit 0.
- Existing exact-head suite: **1,382 passing test/subtest events, 29 skips** in
  the Gradle check; a native JSON run excluding only the new review tests
  confirmed those counts. These are fresh local reruns.
- New review suite: **43 passing events**, plus **four failing native compile
  witnesses** and their failing parent event (5 failure events total).
  No review cases skipped in this environment.

The new tests cover 24 result/entry/error-use cases, nine module-boundary cases,
mixed eligible/held calls with an aliased ioutil import, comments around the
selector and argument including a trailing comma, and five native filesystem
cases. They check audit/editor agreement, no-change identity, original-source
and attribution immutability, fresh compiler attribution and binding partitions,
and idempotence on the use cases. Native compiler/type-checker controls include
same-type parameter shadows, nested and delayed captures, metadata in closures,
aliases and addresses, entry equality, append/slicing/writes, error-path
closures, error-clearing/shadowing guard initializers, discarded results, bare
named-error returns, reused error captures, and import alias collisions.

Reproduce from this test/document branch:

```sh
GOWORK=off GOTOOLCHAIN=go1.25.0 go list -m -json github.com/openrewrite/rewrite/rewrite-go
GOWORK=off GOTOOLCHAIN=go1.25.0 go test ./tests/simplification -run '^TestParkerReadDir' -count=1 -v
# Expected exit 1: only the four sibling declaration witnesses fail.
GOWORK=off GOTOOLCHAIN=go1.25.0 go test ./... -skip '^TestParkerReadDir' -count=1
# Expected exit 0: the original head's suite.
```

The review session registered on source changeset `20261202072527-NshQN` by
syncing only `github/freno` with sources into the original chat directory. No
consumer source was edited. No persisted-LST or expanded corpus validation is
claimed here; Alex owns that work. No merges, releases, or consumer delivery.
