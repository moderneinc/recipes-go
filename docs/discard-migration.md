# Discard migration and writable package variables

`io.Discard` and `ioutil.Discard` are distinct package variables. The latter is initialized from the former; it is not a variable alias. See the [io](https://pkg.go.dev/io#Discard) and [ioutil](https://pkg.go.dev/io/ioutil#Discard) declarations. Replacing a reference can therefore change behavior even when the module supports Go 1.16.

Three native programs reproduce the problem in the previous recipe. Assigning `io.Discard` to a buffer makes a rewritten `ioutil.Discard.Write` start writing to it. Rewriting an assignment to `ioutil.Discard` instead changes the separate `io.Discard` variable. Rewriting `&ioutil.Discard == &io.Discard` changes false to true.

## Transformation and impact analysis

`PreferIoDiscard` scans all supplied compilation units before editing. A direct assignment, tuple/range/select assignment, address observation or unresolved candidate binding for either variable holds all migration candidates in that repository. Test and vendor sources participate, since their writes can affect the same global variables. The scan does not prove the behavior of dependency sources that were not supplied or mutations invisible to the LST.

References must resolve to the exported variable binding. Aliased ioutil imports now migrate as well. A typed template supplies the replacement's io variable binding; import cleanup uses that attribution. An existing unshadowed io alias is reused, and a new import gets an unused qualifier when necessary, including names declared in scanned sibling files. Local type and type-alias names participate in the shadowing check. Shadowed existing qualifiers and dot/blank import cases requiring separate import-usage analysis are held. The nearest supplied go.mod must still declare Go 1.16 or later, and vendor references are not edited.

`AuditDiscardMigration` uses the same decisions and leaves input pointers, source and markers unchanged. Its `Findings` table records both modern and legacy references, binding availability, read/write/address classification, module version, eligibility and a deterministic blocking file/expression. An unresolved imported candidate is reported without claiming a resolved variable. Modern references are included so mutations in one file explain holds in another.

## Verification on 2026-12-02

- Canonical build: 1,531 passing test/subtest events, 29 gated skips. The explicit attribution, identity and race regressions pass.
- The 281-recipe upstream sweep passes over 19 pinned repositories: 1,372 files parse, 11 are constrained and no parser/recipe failures occur.
- Native GitHub corpus: all 16,623 tracked Go files in 41 repositories round trip; 73 go.mod files are scanned. There are 595 audit rows across 15 repositories. Four references in two s3gof3r files migrate, with fresh compiler call/variable attribution and second-run idempotence checks.
- Fourteen legacy references are held in modules declaring Go before 1.16. Three vendor WinIO references and two integration-test references in gh-aw have unresolved variable bindings under the host-based native parser; the audit reports them rather than inventing attribution. The two gh-aw references hold four legacy linter-fixture references elsewhere in that repository. A separate parser probe resolves both when the `integration` build tag is supplied: this is intentional build-context exclusion, not a demonstrated parser defect. The native corpus uses the standard-library importer, not a fully resolved dependency graph for every platform.
- Six native programs run before/after, including the three demonstrated failures and three read-only controls using ordinary, aliased and freshly qualified imports. All 12 fixed-run executions preserve output; three controls actually migrate.
- s3gof3r builds before and after. Its default tests fail on existing vet checks; with vet disabled, the runtime suite requires AWS credentials unavailable here. These are baseline limitations, not claimed passing tests. No consumer changes are delivered.

The refreshed organization-wide search covers 257 of 264 repositories. It finds 43 repository matches, of which 41 contain tracked Go source at the LST revision. The other two matches are a Ruby `.go.tt` template and Dependabot's `Dockerfile.gomod`. Five repositories have no LST and two have no usable search index. Those seven are outside the searchable inventory, not counted as verified.

The initial installed-module run over 83 consumer LSTs (`20261202193917-DHUcM`) produces 442 audit rows and exactly the native two-file patch. Its 50 fewer reference rows are all vendor sources represented in the native scan but absent from the tenant audit. This difference matters because mutation guards can only inspect the compilation units supplied to a run.

The expanded installed-module run (`20261202194714-I18Zm`) completes over 86 consumer LSTs with no recipe errors, 534 audit rows across 12 repositories, and exactly the native two-file patch. The 61 native-only reference rows comprise the 50 vendor references above and 11 gh-aw references in files represented as PlainText. A source-type diagnostic (`20261202195533-9e8iM`) confirms that gh-aw's 4,944 Go files comprise 4,684 CompilationUnits and 260 PlainText files. Its 92 typed reference rows remain held because of unresolved bindings. All 86 consumer checkouts remain clean and no patches are applied.

The first aggregate CSV was exported before the expanded run finished, and `mod study` reused that incomplete cached file afterward. The final counts above come from regenerating that derived aggregate after successful completion and checking per-repository tables.

Verification profiles and native reference decisions are recorded on changeset `20261202072527-NshQN` as `io.moderne.GoDiscardCorpus` (41 rows), `io.moderne.GoDiscardMigrationNative` (595 rows), and `io.moderne.GoDiscardRuntimeVerification` (12 rows).


Independent native controls cover an aliased legacy read beside a package-level `io` declaration, plus existing `io` imports shadowed by local types or grouped type aliases. The original inputs compile and run; the fixed recipe either chooses an available qualifier or preserves the reference, retaining their output. Partial-binding and parallel-execution tests also cover aliases, address observations, fresh compiler attribution and unchanged input trees.
