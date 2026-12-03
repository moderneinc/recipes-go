# Quinn final bounded SDK review of PR 123

**READY at exact source e4226d7682a74c2f735b6e4da7140453a10dd19a**, reviewed
2026-12-03. No blockers found in the six-line collector-local `VisitMarker`
override and its eleven documentation lines in
[PR 123](https://github.com/moderneinc/recipes-go/pull/123).
This tests/docs-only artifact is directly based on that exact source.

The [previous review](https://github.com/moderneinc/recipes-go/blob/bf92cf32d9b3b519996d7cac97fa7f0109ffc41f/docs/global-random-seeding-quinn-rereview.md)
remains valid for pinned SDK v0.0.43. Its READY verdict did not establish
compatibility with the newer base visitor. The current delta changes neither
binding nor module selection, eligibility, statement slots, runtime assumptions,
or import cleanup. Their prior conclusions and documented external GODEBUG and
workspace limitations stand. The nine native runtime controls passed in that
prior review; this final bounded review did not rerun that optional gate.

## Why the override is compatible

I read the downloaded source for both SDK versions. In v0.0.43,
`GoVisitor.VisitMarker` returns its marker unchanged. In public
`v0.0.44-0.20261202142829-41aa2c04f47f`, it visits a `TrailingComma` marker's
`Before` and `After` spaces. `VisitMethodInvocation` visits markers before the
selector and arguments. Thus the old collector collected these comments early
and then again after the children, duplicating and reordering them.

The override restores the old no-op marker behavior only inside `seedComments`.
Its existing `VisitMethodInvocation` remains the sole collector of comma spaces,
after child visitation, matching the printer's position after the last argument.
Other visitors retain their SDK behavior. Returning the marker unchanged neither
rewrites metadata nor introduces mutations. The existing replacement still
preserves statement identity and opaque marker order while removing the migrated
comma marker into a new entries slice. The documentation accurately describes
the need to test both SDKs. This conclusion covers the two tested SDK versions,
not arbitrary future marker semantics.

## Independent results

All runs used `GOWORK=off GOTOOLCHAIN=go1.25.0`. Production `go.mod`, `go.sum`, and
recipe sources are unchanged. The public SDK was selected with a temporary
`-modfile`; there was no local SDK replacement.

| Check | Pinned v0.0.43 | Public v0.0.44-0.20261202142829-41aa2c04f47f |
| --- | --- | --- |
| Exact-head style tests matching `Seed` | 73 passing events, 1 optional runtime skip | 73 passing events, 1 optional runtime skip |
| Prior 17 adversarial subtests, copied unchanged into this artifact | 17 pass (19 events) | 17 pass (19 events) |
| Negative control: same tests with only override removed by temporary source overlay | 17 pass | 16 fail, no-comma control passes |

The 17 subtests compare native Go parser comment order and type-check output,
cover selector/argument/comma boundaries in four statement contexts, adjacent
deleted/retained calls, idempotence, original-tree immutability, statement IDs,
opaque metadata order, and shared marker backing. The negative control's failures
are the twelve comment-order cases and four comma-marker cases. It proves that
these tests detect the newer visitor's failure, rather than merely passing with
the fix. The overlay substitutes the parent commit's file without editing the
production file on disk.

CLI 4.14.4 supplied the compile/check commands via `mod exec ... --dry-run --json`.
Compile passed, then the pinned-SDK repository check passed with **1,415 passing
test/subtest events, 30 skips, zero failures**. That run's compiled test inventory
does not include the added 19 adversarial events; those ran separately above.
I did not repeat root's CLI-bundled SDK gates, canonical build, full corpus, or
persisted-LST witness. The public pseudo-version is the independently tested
newer visitor, not a claim that I tested the CLI's bundled binary or persisted
serialization/deserialization path.

SDK module checksums:

- v0.0.43: `h1:lWBakyUJFm7kq/4v9UnBsmqSjco4tFqAwgD4mJgfHC0=`.
- Public pseudo-version: `h1:Bm7f+jIZXQaHl/GZW6iQMVw7yNvAdp3nWT73143rpx4=`;
  upstream commit `41aa2c04f47f2cc3b4c21ad35c39d046e861e2d0`.

## Reproduction from this artifact

```sh
export GOWORK=off GOTOOLCHAIN=go1.25.0
go test ./tests/style -run 'Seed' -count=1 -v
sdk_review_tmp=$(mktemp -d)
cp go.mod "$sdk_review_tmp/sdk.mod"
cp go.sum "$sdk_review_tmp/sdk.sum"
go mod edit -modfile="$sdk_review_tmp/sdk.mod" \
  -require=github.com/openrewrite/rewrite/rewrite-go@v0.0.44-0.20261202142829-41aa2c04f47f
go mod download -modfile="$sdk_review_tmp/sdk.mod" github.com/openrewrite/rewrite/rewrite-go
go test -modfile="$sdk_review_tmp/sdk.mod" ./tests/style -run 'Seed' -count=1 -v
```

Each combined command on this artifact includes the additional adversarial tests:
92 passing events and the one optional runtime skip. Use
`-run '^TestQuinnSeedRereview'` to isolate the 17 subtests (19 events).

For the negative control, obtain
`recipes/style/remove_deprecated_rand_seed.go` from parent
`c5f868c9a15923d24798e7fc14fb47d522380b92` with `git show` into a temporary file.
Pass a Go `-overlay` JSON file whose `Replace` maps the absolute current source
path to that temporary file, together with the public `-modfile` and the
adversarial test selector. The expected exit status is 1. Without the public
`-modfile`, the same overlay passes with the pinned SDK.

## Session and handoff

Both boards were read and received start/final posts. CLI **4.14.4** synced only
`github/freno` with sources into the same `/home/coder/review` chat directory,
registering session **20261203055828-MjQBY**, observed RUNNING with live progress,
on [source changeset 20261202072527-NshQN](https://dev.moderne.io/results/ALL%2FMajor%20Tech%20Companies%2FGitHub/20261202072527-NshQN).
Freno's tracked tree remains clean. No production modifications, consumer
delivery, merges, releases, whole-organization sync, or additional agents.
Root owns full-corpus verification and final persisted-LST witness/runs;
**Quinn makes no independent persisted-LST claim**. This session ends naturally;
root removes the devpod.
