# Version-aware ioutil replacements

Seven existing recipes replace ioutil APIs introduced in the standard library's `io` and `os` packages in [Go 1.16](https://go.dev/doc/go1.16#ioutil): `PreferIoReadAll`, `PreferIoNopCloser`, `PreferIoDiscard`, `PreferOsReadFile`, `PreferOsWriteFile`, `PreferOsCreateTemp` and `PreferOsMkdirTemp`.

They now scan supplied go.mod files and require the nearest module to declare Go 1.16 or later, within major version 1. Older modules, unavailable or unrecognized go directives, and vendor paths remain unchanged. A parent module cannot override a nested module with an older or missing go directive. Module and source paths are normalized before selecting the nearest module, including paths beginning with `./`. The host compiler and toolchain directive do not authorize increasing the consumer's minimum version. The recipes do not edit go.mod.

The version policy is shared with `PreferOsReadDir` and `AuditReadDirMigration`; their result-use checks are unchanged. Call replacements require an attributed `io/ioutil` method and package selector, and take the replacement method types from a typed template. Each execution owns its editor and import changes. Original arguments, padding and selector comments are preserved.

The call recipes scan same-package declarations before editing, then reuse an unshadowed target import or choose a fresh `io`/`os` alias that avoids import, package and local names. Existing target aliases that may be shadowed, and dot or blank target imports, remain unchanged. This shares the qualifier checks used by `PreferIoDiscard`; its mutation and address guards are unchanged.

The attribution, identity and upstream sweeps supply a supported synthetic module to scanning recipes so version guards cannot make these checks pass by doing nothing. Recipe-specific tests separately verify old, unavailable, nested and vendored modules. These sweeps are transformation robustness checks, not measurements of upstream module eligibility.

## Verification

On 2026-12-02, the canonical build passes 1,506 test/subtest events with 29 gated skips. The Go 1.25.11 race detector passes the ioutil regressions, including 56 concurrent transformations. Those parallel cases report races before the visitor ownership fix. All 280 registered recipes pass the upstream sweep over 19 pinned repositories: 1,372 files parse, 11 are constrained, and no parser or recipe problems remain.

The native GitHub run reads all 11,674 tracked Go files in 39 repositories and 71 go.mod files. All files round trip. It previews 31 changed files across seven repositories, verifies reparsing, call attribution against a fresh parse, no-change pointer identity and second-run idempotence. It uses the standard-library importer, not a full dependency graph. Skeema's Go 1.12 module, including its ioutil.ReadFile and ioutil.WriteFile uses, stays unchanged. Native previews do not edit consumer checkouts.

A controlled program exercising all seven APIs passes on Go 1.15.15 when the recipe preserves its Go 1.15 module. The recipe-generated Go 1.16 variant passes on Go 1.25.11. Compiling that generated variant with Go 1.15.15 fails on all seven newly introduced APIs, demonstrating the compatibility requirement independently of the recipe's assertions. The old toolchain archive is verified against the SHA-256 in the official Go download manifest.

All seven changed consumer repositories have before/after checks under Go 1.27.4. Actions OIDC gateway, CodeQL sync-tool, Simpleforce and glb-director's affected healthcheck module pass build and default tests. Freno builds and its full runtime suite passes with `-vet=off`; default vet fails before and after on an existing nonconstant fmt.Errorf. S3gof3r builds before and after, but its tests have existing vet failures and need AWS credentials unavailable here. Smimesign explicitly rejects Linux application builds and its Windows backend requires a native C toolchain; its changed CMS package tree passes native runtime tests with `-vet=off`, while default vet fails before and after on an existing Fatalf call.

The published `PreferOsReadFile` recipe was run over the complete GitHub organization in [a baseline changeset](https://dev.moderne.io/results/ALL%2FMajor%20Tech%20Companies%2FGitHub/20261202190405-CLD9q). It changes 11 files in four repositories, including four Skeema files despite that module declaring Go 1.12. The original Skeema `fs` package builds with Go 1.15.15; applying the published recipe patch makes that same build fail on `os.ReadFile` in `fs/sqlfile.go` and `fs/testing.go`. The guarded recipe preserves those files. No baseline changes were delivered.

This change guards declared language support and visitor ownership; it does not establish whole-program equivalence when applications reassign exported standard-library variables such as `io.Discard` or `ioutil.Discard`.


## Committed module and tenant LSTs

Installing `github.com/moderneinc/recipes-go@76da23bb635af3eee149fc310cecf4dbc9551c5a` resolves to `v0.43.1-0.20261202190842-76da23bb635a`. A verification-only YAML composite lists the seven recipes and runs against all 83 repositories in the source working set. Run `20261202191008-BJ5ym` succeeds and changes exactly the same 31 files in seven repositories as the native run. Reversing every LST patch against its native preview restores the original file bytes exactly. The patches remain unapplied, and all 83 consumer checkouts are clean.

The [source changeset](https://dev.moderne.io/results/ALL%2FMajor%20Tech%20Companies%2FGitHub/20261202072527-NshQN) holds remotely verified tables: `io.moderne.GoIoutilCompatibilityVerification` has 39 repository rows totaling 11,674 files, 71 modules and 31 preview files; `io.moderne.GoIoutilConsumerVerification` has 14 before/after rows across seven repositories. These are verification records, not delivered changes.


## Expanded corpus and independent regressions

The rebased native scan covers 16,623 Go files and 73 module files across 41 repositories with source. It reproduces the earlier 31 previews byte for byte and adds two gh-aw linter fixtures. The affected gh-aw packages build before and after. Their baseline tests pass, but the deprecation-linter test fails afterward because the fixture intentionally expects diagnostics for deprecated calls; that fixture must be excluded from delivery. The other analyzer still passes. These targeted checks do not establish a whole-repository test pass.

Independent tests cover normal and `./`-prefixed nested modules, Windows separators, directory boundaries and supported nested versions. Native Go 1.15 controls verify that an old nested module remains compilable and that the seven modern replacement APIs require Go 1.16 or later. No consumer changes have been applied.
