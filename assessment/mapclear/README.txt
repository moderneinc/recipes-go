Casey's independent Go range-delete assessment — 2026-12-03

Verdict

The supplied FindMapRangeClear is not semantics preserving. Replacing the
spelling of any sole delete call is insufficient. A sound, deliberately narrow
implementation must prove builtin resolution, the same stable map, the actual
newly declared key, reflexive key equality, and availability/unshadowed binding
of clear at the replacement site. Unknown attribution must cause a skip.

This branch contains only assessment tests and this report. It is based on
recipes-go b65371abe2798887d058d1c7d436889fdd8d4902, independently of Alex's fix.
No production implementation changed. The tests do not approve a future fix.
TestSuppliedBaselineRewritesUnsafePatterns and TestBoundedConsumer deliberately
characterize the unsafe baseline; do not use their expected rewrites as desired
behavior when adopting native_test.go onto the fixed branch.

Reproduce

  CASEY_FRENO=/path/to/synced/github/freno go test ./assessment/mapclear -v -count=1

CASEY_FRENO is optional; only the isolated actual-consumer probe is skipped when
it is absent. The remaining tests have no consumer dependency. TestNativeBoundary
compiles/runs explicit original/replacement pairs, independently of recipe output.
The baseline tests separately establish that the actual recipe produces eight
unsafe forms and the two consumer rewrites. Every native subprocess has a 30s
bound. No source is written to the consumer checkout.

Observed environment: go1.27.4 linux/arm64; CLI 4.14.4; SDK
v0.0.44-0.20261202142829-41aa2c04f47f (as pinned at the supplied recipe commit).
Final command above passed in 5.654s: 38 runtime pairs, five compile-rejection
pairs, one positive file-version compilation, SDK probes and eight baseline
rewrites, plus two semantic checks on an actual consumer source file. These are
bounded examples, not full-corpus or cross-version/toolchain verification.

Native findings (exact distinguishing observations)

  wrong-map:                 before "1 1"       after "0 2" (map lengths)
  wrong-key k+10:             before "2"         after "0"
  range-value / keyless:      before "1"         after "0"
  shadow-delete:             before "1 1"       after "0 0" (length, calls)
  shadow-clear / pkg clear:  before "0 0"       after "1 1"
  assigned-key:              before "0 7"       after "0 99"
  assigned-value:            before "0 7 10"    after "0 99 98"
  assigned-address-effects:  before "0 7 1"     after "0 99 0"
  repeated-call:             before "0 3"       after "0 1" (length, calls)
  changing-call-result:      before "1 0 2"     after "0 1 1"
  slice-range:               before "0 [4 5]"   after "2 [0 0]"
  panicking-key:             before "key 1"     after "done\n<nil> 0"
  each NaN case:             before length 1    after length 0

NaN cases include float, complex, array, struct, interface containing float,
interface containing an array, a struct containing an interface, a named float,
and generic K comparable instantiated with float. Comparable is NOT reflexive.
Delete cannot find these non-reflexive keys; clear removes them. This changes
observable len, range results, and retained contents even without concurrency.

Controls pass for string, nil and empty maps; proven alias map identity; stable
field, dereference and map-index expressions; blank second range variable; pointer
to NaN key; safe composite keys; named maps; generic ~string; finite float keys;
and zero-length arrays of float. The last two emphasize that a type-based gate
can be sound but conservative. An empty map also skips the delete argument call
in both tested variants; that is not a proof that calls are safe generally.

Five original programs compile while replacements fail: Go 1.20 module, Go 1.20
module with toolchain go1.27.4, integer range, non-callable local clear, and the
wrong-map rewrite that leaves an unused local. First two say "clear requires
go1.21 or later"; a new installed toolchain is not a language-version upgrade.
Positive nuance: a file carrying //go:build go1.21 compiles clear even in the
Go 1.20 module under this compiler. A module-only >=1.21 gate is conservative.
Respect nearest enclosing module, effective file version/build context and
unknown version; do not take the maximum version found in a repository.

Bounded consumer evidence

Only github/freno was synced, with sources, from saved search
20261203045716-Jveyn; source c6d00b7785a329ce567c9dedb5be727315470d57, LST build
20261201104605-0XagO. The saved search was broader than this assessment. Local
LST search reported 235+ textual matches in 204 files in this ONE repository
(including vendor/comments); the count was capped and is not a loop count.
A narrower pkg/*.go search reported 15 matches in eight files. No whole-corpus
reach claim is made.

Read through mod navigate and checked source:
https://github.com/github/freno/blob/c6d00b7785a329ce567c9dedb5be727315470d57/vendor/github.com/pmezard/go-difflib/difflib/difflib.go#L169
https://github.com/github/freno/blob/c6d00b7785a329ce567c9dedb5be727315470d57/vendor/github.com/pmezard/go-difflib/difflib/difflib.go#L184

Both loops delete from b2j while ranging over a different map (junk/popular).
The actual baseline visitor produces clear(junk) and clear(popular). Native tests
of the whole source file, isolated in a temporary module, observe:

                     original                 baseline replacement
  junk               index=0, set=1           index=1, set=0
  popular (200 rows)  index=0, set=1           index=200, set=0

Source-only exclusion controls:
https://github.com/github/freno/blob/c6d00b7785a329ce567c9dedb5be727315470d57/pkg/http/api.go#L326
has conditional deletion (not a sole delete body).
https://github.com/github/freno/blob/c6d00b7785a329ce567c9dedb5be727315470d57/vendor/github.com/rcrowley/go-metrics/registry.go#L199
must preserve r.stop(name) as well as deletion.
https://github.com/github/freno/blob/c6d00b7785a329ce567c9dedb5be727315470d57/pkg/proxysql/client.go#L78
is not a range loop and closes a database before deleting one entry.

No whole-consumer build/test, persisted-LST rewrite run, remote bundle, consumer
source edit or delivery was performed. The consumer probe uses the exact source
read from the synced checkout with the pinned SDK, not a claim that the older
persisted LST contains all the newer SDK's metadata.

What the actual SDK proves, and what it loses

Sources are pinned to rewrite commit 41aa2c04f47f:
https://github.com/openrewrite/rewrite/blob/41aa2c04f47f/rewrite-go/pkg/parser/go_parser.go#L2103
https://github.com/openrewrite/rewrite/blob/41aa2c04f47f/rewrite-go/pkg/parser/go_parser.go#L2327
https://github.com/openrewrite/rewrite/blob/41aa2c04f47f/rewrite-go/pkg/parser/go_parser.go#L2730
https://github.com/openrewrite/rewrite/blob/41aa2c04f47f/rewrite-go/pkg/parser/type_mapper.go#L102
https://github.com/openrewrite/rewrite/blob/41aa2c04f47f/rewrite-go/pkg/parser/type_mapper.go#L419
https://github.com/openrewrite/rewrite/blob/41aa2c04f47f/rewrite-go/pkg/parser/type_mapper.go#L564

The probes establish:
- ForEachControl.Variable is MultiAssignment; ShortVarDecl marks :=, absent for =.
  Keyless loops are Empty. Inspect all target slots, including the second slot.
- Builtin marker plus MethodType declaring type builtin distinguish attributed
  delete from a local function named delete. Text alone cannot do so.
- Unnamed map type is JavaTypeParameterized(map,[K,V]); string/float key types
  are explicit FQNs. Alias types unwrap. Named map/basic types lose underlying
  type information in JavaTypeClass, so class-name guessing is not proof.
- Pointer types unwrap. map[*float64]int and map[float64]int both become
  map[float64,int]. Array lengths are dropped: [0]float64 and [1]float64 both
  become array[float64]. This permits conservative skips, not broad acceptance.
- K comparable, K ~string, and K ~float64 all become generic(K,bounds=0).
  The mapped generic variable alone cannot prove a reflexive key type set.
- Fresh parser key declaration/use share a nonnil FieldType pointer. Two local
  x bindings in nested scopes have distinct pointers but structurally equal
  descriptors (same owner/name/type). Structural equality is not binding identity.
  Preservation of binding identity through every historical LST/RPC path was not
  tested here. Use a validated binding identity or lexical scope proof, not names.
- The parser uses best-effort go/types attribution and suppresses type errors
  (go_parser.go:175). It does not set types.Config.GoVersion there. Parse success
  or a builtin marker is not proof of language-version availability, full source
  validity, complete package visibility, purity, aliasing, or absence of shadowing.

Suggested complete proof obligations / conservative eligibility

1. Actual map range, fresh key declared by :=, nonblank identifier; no second
   target except blank. Reject =, keyless and non-map ranges. Exact body contains
   only builtin delete with exactly two ordinary arguments; no extra calls,
   conditional, assignment, defer/go, labels with extra statements, or ellipsis.
2. Delete key resolves to that loop key without computation/conversion/effects.
   Delete map resolves to the same map value as the range expression and remains
   stable during the loop. Begin with the same local/parameter identifier and
   binding; later allow proven stable selector/dereference/index paths. Calls,
   receives, changing indexes and unresolved identity need a skip. Distinct map
   variables require genuine must-alias proof; the positive alias control alone
   does not license assuming all same-typed maps alias.
3. Key equality must be reflexive for every possible key. Go bool/integer/string,
   pointer and channel keys qualify; floats/complex/interfaces do not generally.
   Arrays/structs require recursive proof of compared components; named types
   require underlying type proof; generics require all possible instantiations.
   With current attribution, an explicit whitelist of known bool/integer/string
   keys is a sound narrow starting point. Unknown/shallow/named/generic types
   must not be accepted just because no float member is visible. Pointer/array
   information loss creates known false negatives. Recursion needs cycle bounds.
4. Resolve generated clear to the universe builtin in the target lexical scope.
   Inspect parameters/results, receivers, local short/var/type/const declarations,
   enclosing blocks/if/for/switch initializers, function literals, file imports
   (including named clear imports and dot-import uncertainty), and package-level
   declarations in sibling files. A package-level var/function/type named clear
   can capture the new call even if this file never referred to it before.
5. Require effective language >=1.21, or skip unknown/pre1.21 context. Account
   for nested modules, file constraints, vendored dependency version provenance,
   and partial inputs; host toolchain version is insufficient. A conservative
   supported-module-only policy should state the excluded version cases.
6. Preserve comments/trivia/labels and format the replacement; replacing the loop
   can discard comments attached inside its control/body, even when behavior is
   safe. Recompile output and retain the positive and exclusion controls. Do not
   silently repair unrelated errors or raise the consumer's declared Go version.

These are sufficient proof obligations, not a claim of maximal eligibility.
Arbitrary semantic equivalence/alias/purity proof is beyond the present LST
metadata. A narrow fail-closed implementation is preferable to treating missing
metadata as evidence that no hazard exists.

Primary Go sources consulted

https://go.dev/ref/spec#For_range
https://go.dev/ref/spec#Clear
https://go.dev/ref/spec#Deletion_of_map_elements
https://go.dev/ref/spec#Comparison_operators
https://go.dev/ref/spec#Declarations_and_scope
https://go.dev/doc/go1.21#language

Compiler/runtime source inspected both online and locally in /usr/local/go at
native go1.27.4:
https://go.dev/src/cmd/compile/internal/walk/range.go#L429
  isMapClear requires a map, newly declared key, sole ODELETE, SameSafeExpr for
  both map and key, and IsReflexive(key type); mapRangeClear starts at line 467.
https://go.dev/src/cmd/compile/internal/ir/expr.go#L1061
  SameSafeExpr accepts names by object identity and recursively safe selectors,
  dereferences and indexes; arbitrary function calls are not accepted.
https://go.dev/src/cmd/compile/internal/types/type.go#L1801
  IsReflexive distinguishes float/complex/interface from safe scalar keys and
  recurses through arrays/structs.
https://go.dev/src/internal/runtime/maps/map.go#L756
  Clear removes map contents directly, including NaN-bearing entries, resets
  bookkeeping and seed; it does not look each key up by equality.

No concurrent map read/write executions or unsafe/reflection tricks are claimed
as supported behavioral controls. Map iteration order/allocation timing are not
promised deterministic observations. The tests use singleton maps where final
assigned variables matter, and deterministic counts where order is unspecified.
