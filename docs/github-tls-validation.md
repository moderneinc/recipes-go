# GitHub TLS recipe validation, 2026-12-03

This draft repairs proven TLS settings and reports settings that require review.
No consumer changes have been delivered. A setting named `InsecureSkipVerify`
does not by itself establish an exploitable vulnerability, and an explicit
insecure-mode option remains an application policy decision.

## Current behavior

`AuditTlsVerification` inventories attributed TLS literal fields and assignments,
including parallel assignments and tuple values whose individual values are
unknown. Rows retain written source, binding certainty, test/vendor role and
inline callback context. The audit never edits source.

`EnforceTlsVerification` scans every loaded file before editing. It follows
compiler binding identities through aliases, value copies, `Clone`, direct helper
arguments, factory returns and defined-type conversions. Callback-field writes
and address escapes are resolved after all files contribute type relationships.
A possible custom callback or unknown escape holds
the configuration. The analysis conservatively joins flows across branches,
loops and repeated calls; it does not infer execution order. Exported functions,
indirect calls, anonymous functions and unsupported contexts may therefore hold
configurations that an application-specific analysis could prove safe.

The editor requires an attributed `crypto/tls.Config` literal and a proven
predeclared `true`. It preserves test and vendor files and emits
`ConfigurationHolds` rows explaining declined eligible repairs. Independent
callback-free configurations still change in positive regression tests, including
known `crypto/tls` consumers. The replacement is `!true`, avoiding a reference to
a potentially shadowed `false`.

The SDK is the public pseudo-version
`v0.0.44-0.20261203084606-0be2c1d524c5`, with no local replacement or Go workspace.
Boolean constants require a `builtin` owner and Public/Static/Final flags; nil
requires its attributed `untyped nil` type and no variable binding. The guards
use the representation from the merged
[constant-binding PR](https://github.com/openrewrite/rewrite/pull/10236).
Older persisted LSTs lacking this evidence are inventoried but not repaired.

Opaque named types are possible configuration carriers, including named maps,
arrays, slices, pointers and interfaces. A missing carrier binding holds the
package's configurations. Nested type syntax and attributed package qualifiers
are excluded from that check, while map-literal keys remain value uses.

## Source coverage

[The saved TLS search](https://dev.moderne.io/results/ALL%2FMajor%20Tech%20Companies%2FGitHub/20261202080347-UhGZJ)
found 32 matching files in nine repositories. It covered 247 of the tenant's 264
repositories; seventeen were unavailable to indexed search. The current source
harness includes every saved-search match and its build-selected package siblings:
456 inputs in 25 package groups. Imports resolve through the standard-library
importer, so this harness does not establish complete third-party attribution.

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

All 32 target outcomes pass round-trip, input-immutability and unchanged-identity
checks. The audit still yields 30 settings across seven repositories: fifteen in
repository source and fifteen vendored; eighteen predeclared true, three false,
five user bindings and four dynamic/unresolved. Four settings are in test files.
The other two repositories contain only reads, assertions or comments.

The scanning repair emits **zero changes**, replacing the earlier preview of two
consumer edits. Its two holds are `codeql-action-sync-tool/cmd/root.go` (a call
has no compiler binding) and `gh-actions-lock/internal/ghapi/retry.go` (a call
result has unknown configuration provenance). Earlier consumer build/test results
and combined recipe sweeps predate this scanner and do not validate its decisions.

## Native dependency attribution

A second probe runs `go list -export -deps -json ./...` with `GOWORK=off` and
`GOFLAGS=-mod=readonly` in those two unchanged consumers. It supplies the resulting
compiler export archives to the parser, parses each package and scans all loaded
repository units before editing. This covers the selected non-test Go build;
other platforms, build tags and test packages are outside this probe.

| Repository | Packages | Source files | Repair outcome |
| --- | ---: | ---: | --- |
| gh-actions-lock | 19 | 96 | Held: call result has unknown configuration provenance |
| codeql-action-sync-tool | 11 | 17 | Held: unresolved or anonymous function boundary |

All files round-trip and retain their original tree identity. Both settings are
attributed predeclared true; neither produces an edit. Complete dependency exports
therefore remove one missing-binding diagnosis but do not prove callback absence.
The source changeset publishes these two results as
`io.moderne.GoTlsConfigurationHolds`, including the recipe revision and scope.
They are analysis notes from the native probe, not a cloud recipe run:

```sh
mod study moderne://changeset/20261202072527-NshQN \
  --data-table io.moderne.GoTlsConfigurationHolds
```

## Library and persisted-LST checks

The integrated scanner passes CLI-resolved compile/check commands and the native
Go build and default suite. Native TLS regressions verify accepting and rejecting
custom certificate callbacks, with before/after source and compiler checks.
Attribution and no-change-pointer gates pass. Twenty-nine environment-gated tests
are skipped. These tests cover both legitimate repair and conservative holds.

The preceding assignment-audit revision ran over all 86 working-set repositories:
seventeen audit rows in six repositories, zero source edits. Fifteen values were
dynamic/unresolved and two were user bindings. These persisted trees lack the
predeclared binding evidence required for repair; their findings differ from fresh
source because vendor coverage and project dependency attribution differ.

The tested conversion-fix revision `885acc1` completed repair run
`20261203095019-fw8El` in CLI 4.14.4 across all 86 working-set repositories,
with zero source edits. The audit at SDK revision `53ad1c9`, run
`20261203092737-zFaYn`, returned the same seventeen rows. Its audit implementation,
shared binding guards and SDK are unchanged by the conversion fix.

The full library check and both fresh-source probes pass. Automated independent
review was interrupted by a cybersecurity safeguard before producing a verdict.
This PR remains draft pending independent human review; the interrupted review
must not be treated as approval.

The standard-library [Config documentation](https://pkg.go.dev/crypto/tls#Config)
describes custom verification callbacks and their interaction with
`InsecureSkipVerify`.
