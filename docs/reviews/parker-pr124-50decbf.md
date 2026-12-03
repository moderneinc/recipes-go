# Independent final-head review of PR124

**Verdict: READY at `50decbfc5f7e4470d3463b3d8d5d8ca10ad6e3ce`.**

Parker independently reviewed [PR124](https://github.com/moderneinc/recipes-go/pull/124)
on 2026-12-03. A fresh fetch of `read-dir-result-and-use-safety` and the GitHub
PR API both resolved to
[this exact head](https://github.com/moderneinc/recipes-go/commit/50decbfc5f7e4470d3463b3d8d5d8ca10ad6e3ce).
The freshly fetched main merge base remains
`5dccf8c8333970f8a0f6b13a1b6a624f95cc04ab`.
No remaining source-level blocker was found in this bounded independent review.
This verdict does not claim independent full-corpus or persisted-LST verification;
root owns those checks and the production changes.

This artifact adds one test file and this report only. It changes no production
source, dependency, consumer source, or earlier review report.

## Earlier blockers and fixes

The [earlier report](https://github.com/moderneinc/recipes-go/blob/b31921df536e810512cf1f26b67b953732415bb5/docs/reviews/parker-pr124-9450fbe.md)
correctly blocked the old head: all four native before packages compiled, while
the generated import collided with a sibling variable, function, type or constant.
The [package-name scanner fix](https://github.com/moderneinc/recipes-go/commit/8027e02f85fbe8c2796718b7934b6f41bcadcb93)
now reserves loaded same-package declarations before choosing a new qualifier.
The [existing-import guard](https://github.com/moderneinc/recipes-go/commit/50decbfc5f7e4470d3463b3d8d5d8ca10ad6e3ce)
also accounts for non-variable bindings, including implicit generic receiver
parameters. I read both production changes and reran their controls independently.

The original independent suite is retained in
`tests/simplification/read_dir_independent_review_test.go`. Comparison with
`b31921d` shows only its introductory comment changed; its executable assertions
are unchanged. Its four formerly failing native compiler witnesses now pass.

## New independent adversarial tests

`tests/simplification/parker_read_dir_final_review_test.go` adds **42 passing
test/subtest events**: 39 table cases and three parent tests. None skips.

- **28 existing-import shadow cases:** seven shapes for each of `os`, `disk`,
  `rewriteos`, and Unicode alias `δ`. These cover defined types, aliases, grouped
  aliases, constrained generic function parameters, implicit value and pointer
  receiver type parameters, and a second receiver parameter after `_`.
  Each valid input compiles natively; the audit resolves the call but holds it
  with the shadow reason, and the editor returns the same tree and source.
- **Four unshadowed controls:** those same import names remain eligible, are
  reused by the generated call, compile, and produce the same runtime output.
  This prevents a blanket rejection from making the shadow tests pass.
- **Four package-reservation cases:** mixed multi-name variables, implicit
  constants, grouped defined types and aliases, generic functions, generic
  types and generic aliases force the qualifier through `rewriteos9`.
  Same-package test declarations force `rewriteos4`; external test packages
  and other directories leave `os` available. Both scan orders produce identical
  output. Original and generated packages pass native `go test ./...`, including
  the test files. Sibling trees remain unchanged; second application is unchanged.
- **Three version controls with a colliding sibling:** Go 1.15 holds with the
  original tree pointer, while 1.16 and 1.25.0 migrate using `rewriteos`.

The new suite executes **76 native compiler/test commands** and **64 native
program executions** in isolated temporary modules. Every shadow/control
program runs before and after against a directory containing `a/` and `z` and
returns `a:true;z:false;|<nil>`. Fixture modules explicitly use Go 1.25.0 because
the generic-alias cases require a sufficiently recent language version. The
recipe's older-version gate is tested separately, not inferred from that compiler.

The package helper checks scanner identity, report-only identity, held and
unchanged-file identity, original printed source and the existing attribution
view, and generated attribution against a fresh compiler-backed parser pass.
The attribution view includes entry/result binding partitions, call signatures,
and indexed element types; it is not a claim to compare every possible SDK field.

### Pre-fix sensitivity controls

I ran the new tests in temporary archives of the earlier production revisions,
copying test files only. No production files were patched:

- At `8027e02`, all **28 shadow cases fail their eligibility assertion**, while
  all four unshadowed controls pass (29 failure events including the parent).
- At `9450fbe`, both same-package fallback cases fail their expected-qualifier
  assertion, while the two unrelated-package/directory controls pass
  (three failure events including the parent).

These are expected negative-control failures, not failures on the reviewed head.
They show that the added tests distinguish each fix from its predecessor.

## Independently rerun build and safety gates

Environment: Moderne CLI **4.14.4**, Go **1.25.0**, Linux/arm64, `GOWORK=off`.
`go list -m -json` selects the downloaded public SDK
`v0.0.44-0.20261202142829-41aa2c04f47f`, with no `Replace` and no local workspace.
Module sum: `h1:Bm7f+jIZXQaHl/GZW6iQMVw7yNvAdp3nWT73143rpx4=`.

All of the following were executed in this session:

| Check | Result |
| --- | --- |
| CLI-generated compile command (`testClasses`) | Exit 0; this project has no JVM test sources |
| CLI-generated check command | Exit 0; actually executes `codeQualityBuild` and `codeQualityTest` |
| Canonical `./gradlew build --no-daemon` | Exit 0; native `go build ./...` and full Go tests execute |
| Full check and canonical test counts, each | 1,494 passing events, 29 gated skips, zero failures |
| Reviewed-head portion of each full run | 1,452 passing events, 29 skips; excludes only the 42 new review events |
| `TestRewrittenTreesStayAttributed` | Pass in both full runs |
| `TestNoChangeMeansSamePointer` | Pass in both full runs |

The retained use, module-boundary and attribution tests also pass: captures,
same-type shadows, result/entry escapes, writes and metadata uses, immediate
error guards, damaged/missing/split/collapsed bindings, nearest-module version,
vendor holds, comments, mixed eligible/held calls and idempotence. Optional
gated tests remain skips; they are not counted as passes.

The retained native filesystem controls ran again, including the non-root
permission case. Sorted names, symlinks, empty directories, missing paths and
single argument evaluation behave as expected. A regular file still changes
`PathError.Op` from `readdirent` to `open`; a readable but unsearchable directory
still exposes the deferred-metadata error difference. Both are now covered by
the [production safety documentation](https://github.com/moderneinc/recipes-go/blob/50decbfc5f7e4470d3463b3d8d5d8ca10ad6e3ce/docs/readdir-migration-safety.md).
READY does not assert exact error equivalence or behavior under filesystem races.

## Reproduction and scope

From this tests/document branch:

```sh
export GOWORK=off GOTOOLCHAIN=go1.25.0
go list -m -json github.com/openrewrite/rewrite/rewrite-go
go test ./tests/simplification -run '^TestParkerFinal' -count=1 -v
./gradlew build --no-daemon
```

Both messageboards were read before work and publication. The new session
registered on source changeset `20261202072527-NshQN` by syncing only
`github/freno` with sources into the same `/home/coder/review` chat directory.
Its consumer working tree remains clean. No extra agents, concurrent mod runs,
whole-organization sync, production edits, merges, releases or consumer delivery
were performed. This independent review is complete.
