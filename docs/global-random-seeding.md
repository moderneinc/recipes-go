# Global random seeding: safety and corpus validation

`RemoveDeprecatedRandSeed` previously deleted any call spelled `rand.Seed(...)`.
A run of the tenant's current catalog proposed changes to 23 files in two
repositories, including fixed seeds in Vitess tests and `newSeed()` in freno's
Raft initialization. That helper reads crypto/rand and may panic. Removing its
call also removes argument evaluation. A local receiver called `rand`, `defer`,
and `go` statements exposed further incorrect rewrites in focused tests.

The repair requires attributed package-level `math/rand.Seed`, the precise typed
argument `time.Now().UnixNano()`, and a direct statement-list slot. An owning
loaded go.mod must declare Go 1.20 or later. Nearest nested modules take priority.
Unknown/older modules, dot imports, vendor code, deliberate seeds, other seed
expressions, and calls in labels/control initializers/go/defer remain unchanged.
Comments and statement identity survive removal. Import cleanup runs only on a
changed compilation unit.

The scanner holds modules with visible randautoseed=0 or randseednop=0 overrides
in go.mod, //go:debug, os.Setenv or testing Setenv calls. Unknown environment keys
or GODEBUG values also hold a module. External environment settings, workspace
configuration and indirect environment helpers require separate review. Loaded
source alone does not prove deployment configuration. This recipe does not
promise exact random sequences or cryptographic suitability.

`AuditGlobalRandomSeeding` produces a data table without source markers or edits.
Each typed call reports the nearest module go version, seed classification,
statement position, test/vendor status, eligibility and hold reason. It records
only attributed global calls; unbound method names are not evidence of usage.

## Go behavior

Go 1.20 began automatically seeding the global generator by default. Fixed seeds
still express repeatability and require migration to a local generator rather
than deletion. Go 1.24 made global Seed a no-op by default, but compatibility
settings can restore it. Runtime defaults also depend on module and directive
settings, so the host Go version alone is insufficient.

Primary references: [math/rand.Seed](https://pkg.go.dev/math/rand#Seed) and
[Go compatibility settings](https://go.dev/doc/godebug).

## Verification on 2026-12-02

- Recipe SDK v0.0.43; no local replace or unreleased core dependency.
- Focused negative cases failed before the fix. Default suite passes (1,374
  passing test/subtest events, 29 skipped); canonical `./gradlew build` passes.
  The attribution and original-pointer checks are included in the default suite.
- Every one of 280 registered recipes passed the required 19 pinned upstream
  repositories: 1,372 files parsed, 11 constrained by build configuration,
  zero parse failures, recipe panics or unusable printed output. This sweep is
  not a full build/test of every transformed upstream project.
- The tenant's complete Go file search queued all 264 organization memberships:
  37 repositories currently supplied indexed matches, with 19 memberships not
  searched at that time. Bounded source checkouts also include previously indexed
  gh-aw-mcpg: 38 source repositories, 11,334 tracked Go files and 70 module files.
- On those sources the audit reports 28 typed global-seeding calls in four
  repositories: one eligible clock seed, ten preserved argument expressions and
  seventeen clock seeds in modules targeting Go before 1.20. All 39 potential
  Seed-containing files pass the audit/no-change and output checks. The one
  changed file, freno/pkg/throttle/throttler.go, passes native Go syntax,
  OpenRewrite round-trip and second-run idempotence checks. Other seed calls
  remain byte-identical. Scanning used all Go files for visible configuration.
- Both original and changed freno build with `go build ./...`. Default
  `go test ./...` reaches the same existing vet diagnostic in both copies:
  internal/raft/net_transport.go:506 has a non-constant fmt.Errorf format string.
  The changed pkg/throttle tests pass in both copies. Full runtime tests pass in both copies with `go test -vet=off ./...`; the
  baseline vet diagnostic is not repaired by this change.
- Separately, core main 7887347ec parses and prints all 11,334 source Go files
  byte-for-byte. Neither that check nor the recipe audit resolves complete
  external dependency graphs; both use standard-library attribution. No new
  parser defect is claimed from a passing round-trip corpus.

## Installed CLI verification

Installing committed recipe source ad73c73 into CLI 4.14.2 also exercises the Go
RPC and existing tenant LSTs. The audit run 20261202102610-BVGcf succeeds across
all 82 repositories in the bounded source working set: 25 typed calls in two
repositories, one eligible cleanup, seven argument holds and seventeen older
module holds. Three additional vendor calls from the fresh native source audit
are absent in these older LST results.

The repair run 20261202103038-L8jrk succeeds over the same 82 repositories with
one file changed in one repository and zero errors. Its freno output is
byte-identical to the natively verified output. These patches remain unapplied.

## Reviewable tenant evidence

- [Go corpus search](https://dev.moderne.io/results/ALL%2FMajor%20Tech%20Companies%2FGitHub/20261202095708-j02WT)
- [Typed global Seed search](https://dev.moderne.io/results/ALL%2FMajor%20Tech%20Companies%2FGitHub/20261202101118-4mayn)
- [Original catalog's proposed rewrites](https://dev.moderne.io/results/ALL%2FMajor%20Tech%20Companies%2FGitHub/20261202100429-JdKSH)
- [Source and native findings changeset](https://dev.moderne.io/results/ALL%2FMajor%20Tech%20Companies%2FGitHub/20261202072527-NshQN)

The new Go recipes are verified natively and through the installed CLI. A native
Go module is not a JVM recipe bundle, and a local install does not change the
tenant's deployed catalog. No
consumer changes have been delivered, and no releases or tags were created.

### Comment preservation across SDK versions

Deletion retains comments in source order, including spaces held by a
`TrailingComma` marker. The collector reads those spaces after the invocation's
children and bypasses the base marker traversal, whose behavior differs between
SDK versions. The replacement retains non-syntax markers and discards the comma
marker after its comments move. The independent comment fixtures assert native
Go compilation, comment ordering, idempotence, and input-tree immutability.
Run them against both the pinned module and the CLI's SDK when validating an
integration; a native-only passing result does not cover SDK visitor differences.
