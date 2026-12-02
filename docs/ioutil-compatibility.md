# Version-aware ioutil replacements

Seven existing recipes replace ioutil APIs introduced in the standard library's `io` and `os` packages in [Go 1.16](https://go.dev/doc/go1.16#ioutil): `PreferIoReadAll`, `PreferIoNopCloser`, `PreferIoDiscard`, `PreferOsReadFile`, `PreferOsWriteFile`, `PreferOsCreateTemp` and `PreferOsMkdirTemp`.

They now scan supplied go.mod files and require the nearest module to declare Go 1.16 or later, within major version 1. Older modules, unavailable or unrecognized go directives, and vendor paths remain unchanged. A parent module cannot override a nested module with an older or missing go directive. The host compiler and toolchain directive do not authorize increasing the consumer's minimum version. The recipes do not edit go.mod.

The version policy is shared with `PreferOsReadDir` and `AuditReadDirMigration`; their result-use checks are unchanged. The existing typed templates still perform the replacements. Each editor constructs its own template visitor, preventing parallel executions from sharing cursors and queued import changes. The wrapper drains its delegate's follow-up visitors so imports and formatting complete in native and RPC execution.

The attribution, identity and upstream sweeps supply a supported synthetic module to scanning recipes so version guards cannot make these checks pass by doing nothing. Recipe-specific tests separately verify old, unavailable, nested and vendored modules. These sweeps are transformation robustness checks, not measurements of upstream module eligibility.

## Verification

On 2026-12-02, the canonical build passes 1,506 test/subtest events with 29 gated skips. The Go 1.25.11 race detector passes the ioutil regressions, including 56 concurrent transformations. Those parallel cases report races before the visitor ownership fix. All 280 registered recipes pass the upstream sweep over 19 pinned repositories: 1,372 files parse, 11 are constrained, and no parser or recipe problems remain.

The native GitHub run reads all 11,674 tracked Go files in 39 repositories and 71 go.mod files. All files round trip. It previews 31 changed files across seven repositories, verifies reparsing, call attribution against a fresh parse, no-change pointer identity and second-run idempotence. It uses the standard-library importer, not a full dependency graph. Skeema's Go 1.12 module, including its ioutil.ReadFile and ioutil.WriteFile uses, stays unchanged. Native previews do not edit consumer checkouts.

A controlled program exercising all seven APIs passes on Go 1.15.15 when the recipe preserves its Go 1.15 module. The recipe-generated Go 1.16 variant passes on Go 1.25.11. Compiling that generated variant with Go 1.15.15 fails on all seven newly introduced APIs, demonstrating the compatibility requirement independently of the recipe's assertions. The old toolchain archive is verified against the SHA-256 in the official Go download manifest.

Consumer verification and installed-LST comparison are recorded with the contribution. This change guards declared language support and visitor ownership; it does not establish whole-program equivalence when applications reassign exported standard-library variables such as `io.Discard` or `ioutil.Discard`.
