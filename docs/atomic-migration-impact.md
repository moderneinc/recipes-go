# Typed atomic migration impact

`org.openrewrite.golang.codequality.FindDeprecatedAtomicFunctions` retains its ID for compatibility. Its display name is **Assess typed atomic migration**. The `sync/atomic` free functions are not deprecated; the audit has no SA1019 diagnostic mapping and supplies no automatic fix. It adds informational call markers and an `AtomicMigrationImpact` table, preserving declarations and executable source.

The finder requires an attributed method owned by `sync/atomic`, with its attributed name matching the call. Import aliases and dot imports work. Unrelated receivers, function fields, typed atomic methods and missing method attribution do not become findings. All 39 integer/pointer free functions are covered, including Go 1.23's And/Or functions; nonexistent AddPointer/AndPointer/OrPointer combinations are excluded.

Each row records the resolved function owner/name, call and address source, address shape, LST argument type, required API address type, typed counterpart, required Go version, nearest scanned module minimum, and review limits. The API requirement is Go 1.19 except And/Or, which require Go 1.23. A newer toolchain directive does not raise an old module minimum. Nested modules override their parents, including a nested module with no go directive. Vendored sources report their owning module minimum as unavailable instead of borrowing the consumer's minimum.

The LST argument type is evidence from the parser, not a Go declaration. The pinned parser deliberately unwraps `*types.Pointer` to the pointee type; the API parameter column is separate so it cannot be mistaken for the actual argument's type. Missing argument attribution remains `unknown`. Pointer migration additionally requires proof of `T` and unsafe conversions. No row proves that a declaration can change: callers must inspect initialization, all reads and writes, aliases, escapes, API/layout compatibility, alignment, and the prohibition on copying typed atomics after first use.

## Verification

Two tests failed against the exact PR128 base `fb34f4bbc7eded3fa93d57e0ba7fd4b29f23441d`: an aliased import was missed and an unrelated receiver named `atomic` was marked. Both pass after the owner check. Another test failed before the vendor-version guard, demonstrating an incorrect parent-module minimum.

Native Go compiler (`go/types`) fixtures independently verify owners for aliases, dot imports, shadowed packages, function fields, typed atomic methods, pointer aliases and conversions, plus all 39 free functions. Tests cover address shapes, table rows, version boundaries and nested modules, missing attribution, repeat runs, and source preservation. The CLI 4.14.4 canonical compile (`testClasses`) and check both pass; check runs Go build and tests (see PR129 for the current exact-revision totals). The compile task alone has no Java sources and does not establish Go compilation.

Root review of `4be0c085114f95aa70d0c41c14f07a6e062886c1` exposed a tie between root `.` and a one-letter module directory. The pre-fix regression failed for old, new and missing directives in `a/go.mod`. The private atomic selector now treats the root as a fallback. Regression coverage repeats each old/new/missing case 100 times for `a`, `nested` and `a/b`; the shared simplification helper remains outside this change. The follow-up includes focused race checks and an exact-revision rerun of this bounded corpus, with per-repository row fingerprints retained in `AtomicNativeRegressionComparison`.

## Bounded GitHub corpus evidence

Saved search `20261203033234-0IKbh` (`file:*.go sync/atomic`) was synced with sources for all 21 repositories. The native assessment uses the source snapshots in that changeset, the pinned rewrite-go dependency, and Go 1.27.4 on linux/arm64. It inventories tracked Go files, identifies actual atomic imports, then parses all sibling files in those packages. It is not a remote LST recipe run or an all-platform/all-tenant completeness claim.

| Measure | Count |
| --- | ---: |
| Repositories inventoried | 21 |
| Tracked Go files inventoried | 16,367 |
| Files importing sync/atomic | 331 |
| Candidate packages | 165 |
| Files parsed in candidate packages | 6,257 |
| Impact rows | 1,119 |
| Files with impact rows | 132 |
| Repositories with impact rows | 12 |
| Parse failures / printer differences / recipe source-text changes | 0 / 0 / 0 |
| Files excluded by native build context | 509 |
| Files with partial attribution markers, including exclusions | 6,101 |
| Rows with unknown address type | 268 |
| Vendored rows with owning module minimum unavailable | 317 |
| Rows below typed API module minimum | 191 |
| Rows whose module minimum supports the API | 611 |

The old spelling-based matcher would mark 1,158 calls; 39 are in excluded build-context files and have no method attribution. These are coverage exclusions, not demonstrated unrelated-receiver false positives. No corpus alias recovery was observed; the unit/compiler fixtures demonstrate that correction. Partial attribution commonly reflects unresolved external dependencies; resolving the standard-library function does not establish the type or ownership of every argument. Function values and configurations outside linux/arm64 remain outside this audit. Consumer tracked trees remain unchanged.

The changeset holds native evidence in `AtomicMigrationImpact`, `AtomicNativeCoverage`, and `AtomicNativeAttributionGaps` data tables. Coverage records distinguish this native source pass from a server-side run and identify the source revision and recipe revision.

To reproduce after syncing the bounded changeset with sources, run from this recipe module:

```sh
go run ./tests/style/testdata/atomic-corpus /path/to/bounded-working-set /path/to/evidence
```

The harness reads `.moderne/repos-lock.csv`, emits `coverage.json` and `evidence.jsonl`, and never writes consumer sources. Its candidate/legacy counts are inventory aids, not semantic findings. The root coordinator separately reconciles the complete native corpus.

## References

- [sync/atomic documentation](https://pkg.go.dev/sync/atomic): ergonomic typed alternatives, no deprecation labels, copying and alignment restrictions.
- [Go 1.19 release notes](https://go.dev/doc/go1.19): introduction of the typed atomics.
- [Int32.And](https://pkg.go.dev/sync/atomic#Int32.And): Go 1.23 API minimum, also applicable to the other integer And/Or methods.
