# Quinn independent review of PR 123

Verdict on 2026-12-03: **BLOCKED — preserve trailing-comma comments before approval.**

Reviewed [PR 123](https://github.com/moderneinc/recipes-go/pull/123) at exact
source **350a2ab33eb6f912b2e4ed3d8202a2663675bf56**, branch
`rand-seed-binding-and-version-safety`, against its actual base and merge base
**5dccf8c8333970f8a0f6b13a1b6a624f95cc04ab**. The diff contains seven files,
678 insertions and 56 deletions. This artifact branch adds tests and this report
only; it does not fix production code.

## P2 blocker: a valid multiline call loses an argument comment

The deletion in
[remove_deprecated_rand_seed.go, lines 63–72](https://github.com/moderneinc/recipes-go/blob/350a2ab33eb6f912b2e4ed3d8202a2663675bf56/recipes/style/remove_deprecated_rand_seed.go#L63)
collects comments through `VisitSpace`. However, a trailing argument comma stores
its following space/comment in a `golang.TrailingComma` marker. The SDK's default
marker visitor does not traverse that space. Replacing the invocation with
`java.Empty` loses the marker and its comment.

In a module declaring `go 1.24`, this compiler-valid input:

```go
package main
import ("math/rand"; "time")
func f() {
//a
rand.Seed(//b
time.Now().UnixNano(),//c
)//d
println("after")
}
```

becomes:

```go
package main
func f() {
//a
//b
//d
println("after")
}
```

`//c` is silently deleted. It could contain a rationale or other meaningful
source documentation. This contradicts the PR's explicit comment-preservation
claim. Preserve marker-held comments as well as ordinary spaces, or hold these
calls. `TestQuinnSeedDeletionNativeSyntaxAndComments/line_comments` is an
intentionally failing regression on the exact source. The test establishes
native Go parsing/type-checking before and after, byte-identical SDK parse/print
before rewriting, and stable second-run output; only comment preservation fails.
The independent tests remain red intentionally so the blocker is reproducible.

The pinned SDK marker is defined in
[rewrite-go/pkg/tree/golang/go.go](https://github.com/openrewrite/rewrite/blob/932dac2a8ac23156361022668698f8b8009174e6/rewrite-go/pkg/tree/golang/go.go#L1437).
This finding does not rely on current SDK main or an assembled workspace.

## Exact dependency and build evidence

- Source `go.mod` requires **github.com/openrewrite/rewrite/rewrite-go v0.0.43**.
- The downloaded module identifies upstream source
  **932dac2a8ac23156361022668698f8b8009174e6** and checksum
  `h1:lWBakyUJFm7kq/4v9UnBsmqSjco4tFqAwgD4mJgfHC0=`.
- All recipe validation used `GOWORK=off GOTOOLCHAIN=go1.25.0`; no replacement,
  SDK upgrade or production edit was applied.
- `go build ./...` passed. The CLI-supplied `testClasses` compile command passed.
- The original test suite passed: **1,374 passing test/subtest events, 29 skips**,
  including `TestRewrittenTreesStayAttributed` and `TestNoChangeMeansSamePointer`.
- A detached, untouched worktree at the exact source SHA passed the canonical
  `./gradlew build --no-daemon` in 19 seconds, including license checks.
- The artifact branch's canonical build fails in `codeQualityTest` on the single
  new comment-preservation regression; the Go package build succeeds.
- The complete independent run has **42 passing subtests and one failing
  subtest**, plus a passing four-path module-isolation test. Nine of those passing
  subtests execute native Go toolchains and are opt-in to avoid default downloads.

Reproduce all independent checks:

```sh
QUINN_SEED_RUNTIME=1 GOWORK=off GOTOOLCHAIN=go1.25.0 \
  go test ./tests/style -run TestQuinnSeed -count=1 -v
```

Reproduce only the blocker without toolchain controls:

```sh
GOWORK=off GOTOOLCHAIN=go1.25.0 go test ./tests/style \
  -run '^TestQuinnSeedDeletionNativeSyntaxAndComments/line_comments$' -count=1 -v
```

## What the independent controls establish

- Whole-package compiler checks and recipe tests preserve same-package receiver
  methods, function fields, local import shadows and captured shadows. The audit
  produces no global-call rows for those cases.
- Global calls with callback clocks, same-package clock methods, aliased clock
  return types, wrappers with effects, alternate precision, conversions and
  parentheses remain unchanged. Their audit rows hold argument evaluation.
- Explicit semicolons, adjacent removals, block comments, switch fallthrough,
  type switches and select bodies produce compiler-valid output. For-loop post
  statements, switch initializers and parenthesized call targets remain intact.
- Nearest loaded module wins: a Go 1.24 child is eligible inside a Go 1.19 root;
  `childish` is not part of `child`; a child with no Go directive does not inherit
  the root version. Audit is report-only and unchanged trees retain identity.
- The Go 1.20/1.24 threshold, module `godebug` single/block/default settings,
  module-wide source directives, cross-package `os.Setenv`, unknown keys/values,
  constant keys and unrelated-environment controls behave as intended. Existing
  exact-head tests also pass for testing.Setenv, vendor, dot imports, labels,
  go/defer and other control initializers.

## Native runtime controls and stated limitations

The gated native test compiles/runs scratch modules using exact Go 1.20.14,
1.24.0 and 1.25.0. It checks actual random outputs against local deterministic
sources and counts seed-argument evaluation, rather than assuming host-version
semantics. All nine controls pass:

| Runtime/configuration | Global Seed honored | Argument evaluations |
| --- | --- | --- |
| Go 1.20.14, module 1.20 | yes | 2 |
| Go 1.24.0, module 1.20 | yes | 2 |
| Go 1.24.0, module 1.24 | no | 2 |
| Go 1.25.0, module 1.20 | yes | 2 |
| Go 1.25.0, module 1.24 | no | 2 |
| Go 1.25.0, module restores randseednop=0 | yes | 2 |
| Source directive overrides module randseednop=1 | yes | 2 |
| Workspace overrides module randseednop=1 | yes | 2 |
| Environment overrides source randseednop=1 | yes | 2 |

The two no-op controls set `randautoseed=0` solely to make their oracle output
deterministic; they keep the version-selected `randseednop` default. The old-
module controls confirm that Go 1.24+ does not imply Seed is unconditionally a
no-op. Even a no-op Seed evaluates its argument.

The implementation does not scan go.work or prove external runtime environment
or indirect environment helpers. The PR and exact-head documentation explicitly
state those limitations, so audit eligibility is conditional on default/examined
configuration. Native controls confirm why that qualification matters. See the
primary [Go compatibility settings](https://go.dev/doc/godebug) and
[math/rand.Seed](https://pkg.go.dev/math/rand#Seed) documentation.

I read the PR description and the exact-head `docs/global-random-seeding.md`.
The description's later combined-SDK and corpus results describe separate
assemblies; they are not validation of an SDK upgrade in this exact head, whose
pin remains v0.0.43. I did not treat those reported results as my own evidence.

## Session boundary

Quinn synced only `github/freno` with sources into the chat directory and joined
[source changeset 20261202072527-NshQN](https://dev.moderne.io/results/ALL%2FMajor%20Tech%20Companies%2FGitHub/20261202072527-NshQN)
as session `20261203053806-DSNRz`. Moderne reported this session RUNNING with
live progress in `/home/coder/review`. Freno remained clean at
`c6d00b7785a329ce567c9dedb5be727315470d57`; no consumer test was needed to establish
this source-level blocker. No full-corpus run was repeated, and no production
code, releases, merges or consumer deliveries were made. Alex retains those
responsibilities. This review ends with the concrete blocker and public tests.
