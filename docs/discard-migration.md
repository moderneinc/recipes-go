# Discard migration and writable package variables

`io.Discard` and `ioutil.Discard` are distinct package variables. The latter is initialized from the former; it is not a variable alias. See the [io](https://pkg.go.dev/io#Discard) and [ioutil](https://pkg.go.dev/io/ioutil#Discard) declarations. Replacing a reference can therefore change behavior even when the module supports Go 1.16.

Three native programs reproduce the problem in the previous recipe. Assigning `io.Discard` to a buffer makes a rewritten `ioutil.Discard.Write` start writing to it. Rewriting an assignment to `ioutil.Discard` instead changes the separate `io.Discard` variable. Rewriting `&ioutil.Discard == &io.Discard` changes false to true.

## Transformation and impact analysis

`PreferIoDiscard` scans all supplied compilation units before editing. A direct assignment, tuple/range/select assignment, address observation or unresolved candidate binding for either variable holds all migration candidates in that repository. Test and vendor sources participate, since their writes can affect the same global variables. The scan does not prove the behavior of dependency sources that were not supplied or mutations invisible to the LST.

References must resolve to the exported variable binding. Aliased ioutil imports now migrate as well. A typed template supplies the replacement's io variable binding; import cleanup uses that attribution. An existing unshadowed io alias is reused, and a new import gets an unused qualifier when necessary. Shadowed existing qualifiers and dot/blank import cases requiring separate import-usage analysis are held. The nearest supplied go.mod must still declare Go 1.16 or later, and vendor references are not edited.

`AuditDiscardMigration` uses the same decisions and leaves input pointers, source and markers unchanged. Its `Findings` table records both modern and legacy references, binding availability, read/write/address classification, module version, eligibility and a deterministic blocking file/expression. An unresolved imported candidate is reported without claiming a resolved variable. Modern references are included so mutations in one file explain holds in another.

## Verification on 2026-12-02

- Canonical build: 1,531 passing test/subtest events, 29 gated skips. The explicit attribution, identity and race regressions pass.
- The 281-recipe upstream sweep passes over 19 pinned repositories: 1,372 files parse, 11 are constrained and no parser/recipe failures occur.
- Native GitHub corpus: all 11,674 tracked Go files in 39 repositories round trip; 71 go.mod files are scanned. There are 492 audit rows across 14 repositories. Four references in two s3gof3r files migrate, with fresh compiler call/variable attribution and second-run idempotence checks.
- Fourteen legacy references are held in modules declaring Go before 1.16. Three vendor WinIO references have unresolved variable bindings under the host-based native parser; the audit reports them rather than inventing attribution. The native corpus uses the standard-library importer, not a fully resolved dependency graph for every platform.
- Six native programs run before/after, including the three demonstrated failures and three read-only controls using ordinary, aliased and freshly qualified imports. All 12 fixed-run executions preserve output; three controls actually migrate.
- s3gof3r builds before and after. Its default tests fail on existing vet checks; with vet disabled, the runtime suite requires AWS credentials unavailable here. These are baseline limitations, not claimed passing tests. No consumer changes are delivered.
