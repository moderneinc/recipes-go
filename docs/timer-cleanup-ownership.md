# Timer and ticker cleanup ownership

`EnsureTickerStopped` and `EnsureTimerStopped` add `defer Stop()` only to a fresh,
compiler-bound local result of `time.NewTicker` or `time.NewTimer` whose uses stay
in the creating function. `AuditTimerCleanup` reports the same decisions without
editing source. All three expose `TimerCleanupDecisions`.

The previous cleanup visitor inserted a stop even when the resource escaped.
In `github/git-sizer`, `progressMeter.Start` stores its ticker on the receiver and
starts a goroutine that uses it after `Start` returns. Adding a deferred stop to
`Start` stops progress reporting. The repair preserves that source.

The ownership check permits direct channel receives, select receives, range over
the channel, synchronous Reset calls and discarding a local reference. It holds
returned resources/channels, stores, aliases, address observations, closures,
asynchronous uses, reassignment and unsupported uses. An existing Stop suppresses
insertion only when it is reached directly after
acquisition (allowing inert discards and receives from that resource) and either
is deferred there or is the final resource use. Conditional stops, returns or
possible panics before defer registration, and later resets do not establish
complete cleanup. Acquisitions inside loops are held because defers
accumulate until the function returns. Functions containing `goto` are also held:
a backward jump can re-enter an acquisition block. The hold is scoped to that
function, not sibling or nested functions. Missing, split, reused or inconsistent
compiler bindings prevent an edit. Vendor files are reported but not edited.
`time.AfterFunc` is outside these recipes: stopping it on function return can
cancel its intended callback.

This is a local lifetime cleanup, not a finding that every unstopped resource
leaks a goroutine. Since Go 1.23, the collector can recover unreachable timers and
tickers without Stop; reachable timers still need an owner to decide when to
stop their activity. See the Go documentation for
[NewTicker](https://pkg.go.dev/time#NewTicker) and
[NewTimer](https://pkg.go.dev/time#NewTimer).

## Verification

- Twenty-two new ownership regression cases reproduce incorrect edits before
  the fix. The full Go suite passes 1,600 test/subtest events, with 29 existing
  gated skips. Focused race checks and the canonical Gradle check pass.
- A native GitHub sweep covers 41 repositories, 16,623 Go source files and 73
  module files. It reports 240 constructor sites in 16 repositories, including
  27 eligible sites producing 21 changed files in four repositories. Outputs
  reparse, match fresh call attribution and are idempotent.
- A runtime witness uses the actual git-sizer meter source. Original and fixed
  output continue reporting after Start returns; the catalog output fails the
  witness three times. All three variants compile; runtime checks use the race
  detector. This isolates the meter package, not the whole git-sizer application.

- Freno builds before and after the generated three-file patch. Its full test
  command hits the same pre-existing vet errors in both versions; all tests pass
  in both versions with vet disabled. Verification uses its declared modern Go
  toolchain (the recipe SDK itself is tested with Go 1.25.11).

- Independent review reproduced conditional Stop being mistaken for complete
  cleanup. The fix adds coverage for both resource kinds, early exits and
  deferred reactivation. A second review reproduced repeated acquisition through
  backward `goto`; both resource kinds are now held. Those regressions, same-tree
  and fresh-parse idempotence checks, and the full suite pass.
- Both changed Cosmo packages compile (they contain no tests). gh-ost builds
  before/after; its integration tests need unavailable Docker in both snapshots.
- Vitess needs Go 1.22.12 for verification: Go 1.27 cannot link its existing
  runtime.roundupsize reference. Changed production packages and affected test
  packages compile before/after with Go 1.22.12; database end-to-end tests are
  not executed.

Native parsing and this ownership proof cover the supplied source snapshot.
Persisted trees with missing binding metadata are held rather than inferred from
identifier spelling. No consumer changes are delivered by this contribution.
