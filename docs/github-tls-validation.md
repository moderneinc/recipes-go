# GitHub TLS recipe validation, 2026-12-02

The tenant organization is `ALL/Major Tech Companies/GitHub` (264 repositories).
No consumer changes were delivered. The original and revised results below use
different parser versions and deliberately distinguish persisted LSTs from fresh
source parsing.

## Discovery and original behavior

[Saved search](https://dev.moderne.io/results/ALL%2FMajor%20Tech%20Companies%2FGitHub/20261202080347-UhGZJ)
for `lang:go InsecureSkipVerify select:file` found 32 files in nine repositories,
including vendored dependencies and references that only read the field. Search
covered 247 of 264 repositories; seventeen were unavailable to indexed search.

[The original v0.36.0 recipe run](https://dev.moderne.io/results/ALL%2FMajor%20Tech%20Companies%2FGitHub/20261202080824-81GpP)
changed four files in four repositories, with zero repository errors:

- `github/gh-ost/go/mysql/connection_test.go`: a test configuration.
- `github/cosmo/router-tests/security/tls_test.go`: three test configurations.
- `github/gh-actions-lock/internal/ghapi/retry.go`: an integration-test insecure-mode path.
- `github/codeql-action-sync-tool/cmd/root.go`: the explicit `--insecure` option.

These results do not establish exploitable vulnerabilities. The test-file example
is recorded as `tls-test-and-binding-safety` in `io.moderne.RecipeIssues` on the
[source changeset](https://dev.moderne.io/results/ALL%2FMajor%20Tech%20Companies%2FGitHub/20261202072527-NshQN).

## Recipe and parser changes

`AuditTlsVerification` reports typed TLS literal fields and assignments, their
written value, binding certainty, test role, vendored origin and custom callbacks.
It makes no source edits. Callback presence is context, not proof of safe checking.

`EnforceTlsVerification` now requires an attributed `crypto/tls.Config` and a
proven predeclared `true`. It skips Go test files, vendored dependencies, custom
callbacks and unresolved/dynamic values. It changes `true` to `!true`: introducing
the name `false` would be unsafe where that name is shadowed. A native Go execution
with `const false = 1 == 1` prints `true true false` for the original value, old
replacement and new replacement respectively.

The SDK is pinned to public commit `41aa2c04f47f`
(`v0.0.44-0.20261202142829-41aa2c04f47f`) from
[openrewrite/rewrite PR 10236](https://github.com/openrewrite/rewrite/pull/10236),
rebased onto main `6a30d814b`. It retains constant bindings and marks references proven by the type checker to
belong to the predeclared universe. Older LSTs need rebuilding before automatic
repair can use this evidence. The existing AWS format-string helper now checks the
`Final` flag because an attributed identifier can be a constant; its existing
constant-format regression continues to pass unchanged.

This SDK also contains the upstream captured-variable identity fix needed by
[the guarded ReadDir migration](https://github.com/moderneinc/recipes-go/pull/124).
Both recipe drafts use this same public SDK: a later pseudo-version from a different
branch alone would not prove that both features are present. No local replacement,
Go workspace, upstream tag or release is needed. The public module archive has
593 files, all byte-identical to the source checkout; its module tree also matches
the previously tested combined SDK exactly.

## Fresh source comparison

The nine repositories were synced from the saved search. A native SDK harness
grouped the 32 matching files with same-package siblings: 457 input files in 25
package groups. It resolved standard-library imports and same-package declarations;
it did not install or fully resolve every third-party dependency. All 32 target
files round-tripped. This is targeted TLS analysis, not a complete build of nine
repositories.

| Repository | Revision | Matching files |
| --- | --- | ---: |
| github/gh-ost | dfb342a4b391b7593a71927976f8841c2ac33219 | 9 |
| github/cosmo | 7bd291279da01dece36bc9ba389f5b7da3f8a92a | 6 |
| github/vitess-gh | 6b8851d007d5e863951fdcc00e4aa873517c52fd | 5 |
| github/skeema | fbbd0d5658807777e8e0df5cdb090e55b789a588 | 4 |
| github/codeql-action-sync-tool | d68c95386a23a3e2ac8a0c593b3809fffd5de199 | 2 |
| github/freno | c6d00b7785a329ce567c9dedb5be727315470d57 | 2 |
| github/gh-combine | 2e351102eedf8f875bf67d98e682e2bb93219118 | 2 |
| github/gh-actions-lock | 51e225430bcfc2a0fd314efe2c24072dcf57f24e | 1 |
| github/gh-aw-mcpg | 3032c964d52d418811d3c5480b0258fff852f3d5 | 1 |

The audit produced 30 typed settings across seven repositories: fifteen in
repository source and fifteen in vendored source. Eighteen values were proven
predeclared true, three false, five user bindings, and four dynamic or unresolved.
Four settings were in Go test files. The other two repositories contain only
reads, assertions or comments, so correctly produce no settings rows.

The revised repair changes two repository files: the same insecure-mode paths in
gh-actions-lock and codeql-action-sync-tool listed above. All test and vendored
settings remain unchanged. Both outputs pass native Go syntax parsing, SDK
round-tripping and a second recipe application. These remain policy decisions for
review: successful compilation does not make changing an explicit insecure option
appropriate for every deployment.

Both consumers pass `go build ./...` before and after the actual emitted patches,
and `go test ./... -count=1 -timeout 5m` after them, in isolated worktrees on
Go 1.27.4. The CLI build resolver reported no supported build tool for these
repositories, so native Go commands were used. The test suites passing does not
prove they cover the insecure-mode behavior.

## Library validation

The committed Go module was installed in CLI 4.14.2 as
`github.com/moderneinc/recipes-go@v0.43.1-0.20261202085102-3aa5b6416c5a`.
Both recipes then ran locally over all 56 repositories in the source working set:

- Audit run `20261202085235-rKe7p`: seventeen settings rows in six repositories,
  zero source edits. Fifteen values were dynamic/unresolved and two were user
  bindings; the older LSTs have no proven predeclared boolean markers.
- Repair run `20261202085504-Z6rSD`: all 56 complete, zero source edits. The binding
  guard correctly declines repair until those LSTs are rebuilt.

The persisted and native row counts have different coverage: the native harness
includes vendor source omitted from the loaded LSTs, but its limited importer
misses two vitess-gh assignments that the persisted project attribution resolves.
Fresh parsing alone does not guarantee complete type attribution.

The fresh native findings are published as `io.moderne.GoTlsAudit` (thirty rows
in seven repositories), with `io.moderne.GoTlsValidation` provenance (nine rows,
one per repository), on the
[source changeset](https://dev.moderne.io/results/ALL%2FMajor%20Tech%20Companies%2FGitHub/20261202072527-NshQN).
They are git-note tables from the native validation, rather than a cloud run of the
new module. Read them with:

```sh
mod study moderne://changeset/20261202072527-NshQN --data-table io.moderne.GoTlsAudit
mod study moderne://changeset/20261202072527-NshQN --data-table io.moderne.GoTlsValidation
```

- The canonical `./gradlew build` passes, including native build, the complete
  default test suite, and license checks. Twenty-nine gated tests are skipped.
- All fourteen targeted TLS tests pass, covering unrelated structs/map keys,
  shadowed booleans, aliases/elided literals, comments, custom callbacks, tests,
  vendored paths, assignment auditing and data tables.
- `TestRewrittenTreesStayAttributed` and `TestNoChangeMeansSamePointer` pass.
- `REALWORLD_REPOS=1 go test ./tests/ -run '^TestParseRealRepos$' -count=1 -v -timeout 60m`
  sweeps all 280 registered recipes over nineteen pinned upstream repositories:
  1,372 files parse, eleven are excluded by build constraints, no parse failures,
  recipe panics or unusable outputs. This sweep checks parse/print behavior, not
  compilation or behavioral correctness of every recipe output.

The TLS API permits custom verification callbacks with `InsecureSkipVerify`;
see the [standard-library Config documentation](https://pkg.go.dev/crypto/tls#Config).


## Shared public SDK verification

With `GOWORK=off`, the canonical `./gradlew build` passes 1,356 test/subtest
events with 29 gated skips. Both required attribution and no-change identity
gates pass. The sweep of all 280 registered recipes over 19 pinned upstream
repositories has 1,372 successful parses, 11 build-constrained files and zero
failures. Dependency inspection confirms the downloaded module cache directory
and no replacement. The TLS and ReadDir drafts have identical `go.mod` and
`go.sum` files, so neither draft's dependency update drops the other's SDK fix.
