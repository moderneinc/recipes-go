# Quinn bounded re-review of PR 123

Verdict on 2026-12-03: **READY at c5f868c9a15923d24798e7fc14fb47d522380b92.**
The previous comment-loss blocker is fixed. No remaining blocker was found in
this bounded review of the fix and the concerns from my prior review.

Reviewed [PR 123](https://github.com/moderneinc/recipes-go/pull/123) at the exact
[requested source](https://github.com/moderneinc/recipes-go/commit/c5f868c9a15923d24798e7fc14fb47d522380b92),
whose merge base with main remains `5dccf8c8333970f8a0f6b13a1b6a624f95cc04ab`.
This test/doc-only artifact is directly based on that head. It supersedes the
BLOCKED verdict in my [prior report](https://github.com/moderneinc/recipes-go/blob/82798335acd53b6fd49ab20a6dd961db29a16596/docs/global-random-seeding-quinn-review.md)
for the new head only; the earlier failure remains valid for `350a2ab`.

## Source review

The production delta from `350a2ab` changes only
`recipes/style/remove_deprecated_rand_seed.go`. The collector visits a method
invocation's children and ordinary padding first, then the trailing-comma
marker's `Before` and `After` spaces. This agrees with the pinned SDK's
`GoPrinter.VisitMethodInvocation`: those spaces print after argument padding.
The statement replacement filters the migrated `TrailingComma` marker into a
new slice, retaining other marker entries and the statement ID. This avoids
mutating the original markers' shared backing.

The rest of the delta imports the prior independent tests, adds two mixed
comma/comment fixtures and checks original-tree printing after the rewrite.
The binding, module, compatibility and statement-slot decisions are unchanged.
I also reread the final source and current PR description against the previous
readiness concerns; the documented external-configuration limits remain explicit.

The SDK pin remains **v0.0.43**, checksum
`h1:lWBakyUJFm7kq/4v9UnBsmqSjco4tFqAwgD4mJgfHC0=`. All checks used
`GOWORK=off GOTOOLCHAIN=go1.25.0`, with no dependency replacement or production
edit. SDK printer, visitor and marker behavior were read from that downloaded
module, not from SDK main.

## Independent evidence

Before adding tests, the exact-head independent suite passed **51 test/subtest
events**, including **45 subtests** and all nine native runtime controls. This
includes the formerly failing `line_comments` case, mixed comma comments,
binding/evaluation controls, module isolation and compatibility precedence.
The CLI-provided compile command also passed.

The new `global_random_seeding_quinn_rereview_test.go` adds **17 subtests**
(**19 test/subtest events**):

- Twelve native syntax/type-checked comment-ordering cases cross three layouts
  with four statement contexts. Layouts cover every selector/argument boundary,
  line comments and multiline block comments. Contexts cover a final statement,
  switch fallthrough, select boundaries, and adjacent deleted/retained calls.
  The native parser's ordered comment list is compared before/after. Each case
  also checks SDK round-trip, original-tree immutability and a stable second run.
- Five structural cases place a trailing-comma marker first, middle, last or
  alone, plus a no-comma control. They check that the replacement has the same
  statement ID, removes only the comma marker, preserves opaque metadata and
  its order, preserves the nonempty marker-container ID, and leaves the original
  markers and their shared backing intact. These checks inspect the resulting
  tree after scheduled import cleanup, independently of printed syntax.

All 17 new subtests pass. The CLI-provided check command and the canonical
`./gradlew build --no-daemon` both pass on the artifact: **1,434 passing
test/subtest events, 30 gated skips, zero failures**. This is the requested
head's 1,415 events plus 19 new events. Attribution and original-pointer gates
pass. The opt-in runtime gate was exercised separately, so its default skip is
not missing runtime evidence.

Reproduce the exact-head imported independent tests (including runtime controls):

```sh
QUINN_SEED_RUNTIME=1 GOWORK=off GOTOOLCHAIN=go1.25.0 \
  go test ./tests/style -run '^TestQuinnSeed' -count=1 -v
```

Reproduce only the additional artifact tests:

```sh
GOWORK=off GOTOOLCHAIN=go1.25.0 \
  go test ./tests/style -run '^TestQuinnSeedRereview' -count=1 -v
GOWORK=off GOTOOLCHAIN=go1.25.0 ./gradlew build --no-daemon
```

On the artifact, the first command also includes the added re-review tests.
The native controls execute Go 1.20.14, 1.24.0 and 1.25.0, including module,
directive, workspace and environment precedence and argument evaluation. Their
expected results match the prior report; all nine were rerun successfully here.

## Boundaries and handoff

This is source review, native fixture/compiler validation and repository build
verification. Root owns full-corpus and persisted-LST verification; I did not
repeat or claim those results. Workspace/external GODEBUG and indirect runtime
configuration remain the documented deployment-review limits, not newly proven
safe by these tests. No production code, consumer source, releases, merges or
delivery changed, and no additional agents were started.

Using **CLI 4.14.4**, I synced only `github/freno` with sources into the same
`/home/coder/review` chat directory again. The new registered session is
`20261203055231-amnGZ` on
[source changeset 20261202072527-NshQN](https://dev.moderne.io/results/ALL%2FMajor%20Tech%20Companies%2FGitHub/20261202072527-NshQN).
Moderne reported it RUNNING with live progress. Freno's tracked tree remains
clean. Both boards carry the start and final handoff with public artifact links.
The session finishes naturally; root retains devpod cleanup.
