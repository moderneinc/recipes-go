Casey's independent exact-source Go map-clear review — 2026-12-03

Verdict: READY for exact production head
545b873b395ca9a37d98a395c841e69bfe34d572. No concrete blocker found in
this bounded review. This is not a release, merge, or consumer-delivery approval.

Review target:
https://github.com/moderneinc/recipes-go/pull/131
https://github.com/moderneinc/recipes-go/compare/b65371abe2798887d058d1c7d436889fdd8d4902...545b873b395ca9a37d98a395c841e69bfe34d572

Artifact branch: review/go-map-clear-casey-545b873, based directly on that head.
Only this report and tests/style/map_clear_casey_review_test.go are added.
Production files are identical to the reviewed head. Alex owns implementation,
whole-corpus and persisted-LST verification. No other agents were started.

Prior independent proof obligations were read from the unchanged assessment:
https://github.com/moderneinc/recipes-go/blob/0925b7e3b89597b66491cda189df27aecc82b535/assessment/mapclear/README.txt

Its TestSuppliedBaselineRewritesUnsafePatterns and TestBoundedConsumer deliberately
characterize b65371a's unsafe behavior. They are not copied onto this branch or
reinterpreted as expectations for the fix. NativeBoundary is a separate semantic
oracle; its previous run is not counted as validation of 545b873.

Source review

- The historical recipe ID remains registered. It is now a scanning recipe;
  the ordinary Editor with no scan context holds for unknown module version.
  Data-table metadata explains that a hold is not a defect finding.
- Scanner records package clear AND delete declarations by normalized directory
  and package. DeclarationBlock and TypeDecl recursion covers grouped forms.
  Native tests confirm single-file attribution cannot substitute for this scan.
  Package guards intentionally over-hold receiver methods with these names.
- MethodType must identify builtin delete with exactly two arguments. Local
  clear identifiers are checked conservatively throughout the file, and sibling
  clear declarations through the scan. Other scopes/files can cause harmless
  over-holds; this is not a maximal scope-resolution implementation.
- The key must be newly declared with :=, nonblank, and identical by FieldType
  pointer to the delete key. The optional second range target must be blank.
  Equal descriptor content is insufficient. Missing map/key/builtin attribution
  and copied-but-equal binding descriptors are held in independent tests.
- Map expressions are the same attributed identifier or recursively stable field
  path by binding identity. Calls and unproven alias variables are not accepted.
  Existing wrong-map/key, effectful expression, assignment and extra-body tests
  remain passing; no broadening to inferred aliases is attempted here.
- Primitive bool/integer/string key attribution is accepted. NaN-capable,
  unknown/named/composite/generic keys are held. SDK pointer erasure means *int
  keys can pass safely while *float64 and *any are conservative holds; the latter
  does not imply pointer equality itself can be non-reflexive. Tests distinguish
  these false negatives from genuinely non-reflexive float/interface cases.
- Nearest module wins, including a child with no version; component boundaries
  and Windows path normalization are checked. Unknown/pre-1.21 context holds.
  Host toolchain and unrelated newer modules do not authorize a rewrite. This is
  a conservative module policy, not general file-build-constraint reasoning.
- Internal comments cause a hold with exact tree identity. Prefix comments are
  retained by the replacement (existing positive control). Native tests and the
  root's source-boundary tests cover formatting and vendor/generated exclusions.
- The template supplies attributed builtin clear and preserves its Builtin name
  marker. The per-call copy specializes both MethodType and Name.Type to the
  actual map parameter. Five consecutive differing map signatures are checked
  against freshly parsed output, including exact parameter-type object identity.
  Earlier outputs, the source delete signature and template reuse remain intact.
  A second application returns the same tree with no decision rows.

Independent regression coverage

Eight new top-level tests, 51 passing test/subtest events:

1. Sibling declarations: func, var, grouped var, multi-name var, grouped
   multi-name var, plus clear grouped const/type. Same package holds, while a
   different directory or external test package does not poison the candidate.
2. Binding/builtin proof: six missing/copied/non-builtin attribution cases,
   each with a fresh-attribution positive control.
3. Conservative keys: eleven key forms plus named maps, named keys and generic
   ~string. Holds retain the exact source-tree pointer.
4. Module precedence: six cases repeated twelve times to vary map iteration,
   including unknown nested version, old grandchild, false prefix match, new
   child, Windows paths and no enclosing module.
5. Comments/local shadows: five internal comment locations and five local
   parameter/result/initializer/grouped-var/closure clear bindings.
6. Template isolation: five map signatures; original call and type preservation,
   builtin marker, MethodType/Name.Type agreement and second-run identity.
7. Native sibling counterexamples: original, actual held output, and deliberately
   forced clear for grouped multi-name declarations of clear and delete.
8. Native actual-output checks: string, nil map, pointer-int, float NaN,
   interface NaN and pointer-NaN conservative hold; forced-clear NaN controls.

Native observations on Go 1.27.4 linux/arm64, using temporary Go 1.21 modules:

  sibling clear:   original/held "0 0"; forced clear "1 1" (len, calls)
  sibling delete:  original/held "1 1"; forced clear "0 0" (len, calls)
  float NaN:       original/held "1";   forced clear "0" (len)
  interface NaN:   original/held "1";   forced clear "0" (len)
  string, nil, pointer-int: original/emitted "0"
  pointer-NaN: original/held "0" (safe but deliberately not emitted)

These are eight original/actual-output native pairs and four additional forced
counterexamples, twenty bounded subprocess runs. Each subprocess has a 30s timeout.
The forced outputs are semantic counterexamples, never desired recipe outputs.

Validation

CLI 4.14.4, Go 1.27.4 linux/arm64, JDK 25; SDK remains pinned to
v0.0.44-0.20261202142829-41aa2c04f47f. No dependency replacement was introduced.

- mod exec MODERNE_BUILD_TOOL_COMPILE dry run supplied the Gradle testClasses
  command; that command passed. It has no Java sources in this repository.
- go build ./... passed, independently compiling the actual Go implementation.
- Focused map-clear tests passed: 103 test/subtest events, no failures or skips.
- Same focused tests with -race passed: 103 events, no failures or skips.
- The mod-supplied Gradle check passed after the final test assertions:
  1,829 passing test/subtest events, 29 skips, zero failures. It runs Go build
  and the full go test ./... -count=1 -v suite. Counts include parent tests and
  subtests, not repositories. Existing attribution and identity sweeps passed;
  explicit scan-aware tests above validate positive output more strictly.
- git diff --check passed. Only tests and this documentation differ from head.

Reproduction from this branch:

  go build ./...
  go test ./tests/style -run 'TestCaseyMapClear|TestMapClear|TestFindMapRangeClear' -count=1 -v
  go test ./tests/style -run 'TestCaseyMapClear|TestMapClear|TestFindMapRangeClear' -race -count=1 -v
  mod exec . MODERNE_BUILD_TOOL_COMPILE --dry-run --json
  mod exec . MODERNE_BUILD_TOOL_CHECK --dry-run --json

Run each command returned by mod unchanged. In this devpod they selected
./gradlew testClasses and ./gradlew check with the CLI verification init scripts,
JDK 25 and the local Maven cache. The CLI excludes unrelated license/style tasks.
Raw local logs are transient; this report, reproducible test sources and commit
are the durable evidence.

Scope and handoff

Rejoined changeset 20261203045716-Jveyn with --with-sources in the existing
/home/coder/assessment checkout, only github/freno. Session 20261203051441-XLv9I
advertises this review. The consumer checkout is unchanged. Both boards were read
and updated. No whole-consumer build, new corpus pass, persisted-LST run, consumer
source edit, delivery, merge, release, or production-code change was performed.
This review assumes the scanner receives the relevant module/package inputs;
it does not establish completeness or attribution preservation of historical LSTs.
Those integration and corpus checks remain Alex's independently owned evidence.
