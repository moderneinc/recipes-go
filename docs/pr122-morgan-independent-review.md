# Independent review of PR122 at 4e26d29

**Verdict: BLOCKED at the exact reviewed head.** Two reproducible findings below contradict the advertised custom-verifier hold and assignment inventory. This is Morgan's independent tests/documentation artifact, not production remediation or consumer delivery.

Reviewed [PR122](https://github.com/moderneinc/recipes-go/pull/122) at [4e26d29d5dbf9dfa698b7d8e9f61525ace74a647](https://github.com/moderneinc/recipes-go/commit/4e26d29d5dbf9dfa698b7d8e9f61525ace74a647), against its actual merge base with fetched main, [5dccf8c8333970f8a0f6b13a1b6a624f95cc04ab](https://github.com/moderneinc/recipes-go/commit/5dccf8c8333970f8a0f6b13a1b6a624f95cc04ab). Production files and dependencies are unchanged by this artifact.

Environment: Moderne CLI 4.14.4; Go 1.27.4 linux/arm64; JDK 25; `GOWORK=off`; public SDK `github.com/openrewrite/rewrite/rewrite-go v0.0.44-0.20261202142829-41aa2c04f47f`. `go list -m -json` confirms that version with no replacement. The source changeset session was registered by syncing only `github/gh-actions-lock` with sources into the same `/home/coder/review` chat directory. That registration is not consumer verification.

## P1: Custom verification installed outside the literal is rewritten

[EnforceTlsVerification's gate, lines 66–74](https://github.com/moderneinc/recipes-go/blob/4e26d29d5dbf9dfa698b7d8e9f61525ace74a647/recipes/style/enforce_tls_verification.go#L66-L74) calls [hasCustomTlsVerifier, lines 31–42](https://github.com/moderneinc/recipes-go/blob/4e26d29d5dbf9dfa698b7d8e9f61525ace74a647/recipes/style/tls_verification.go#L31-L42), which sees only fields in that literal. It has no configuration identity, alias, escape or subsequent-write analysis. For example:

```go
func config(verify func(tls.ConnectionState) error) *tls.Config {
    cfg := &tls.Config{InsecureSkipVerify: true}
    cfg.VerifyConnection = verify
    return cfg
}
```

The actual editor changes the literal to `InsecureSkipVerify: !true`, even with the callback assignment visible in the same function. This also happens when the callback is installed through a pointer alias, on a value copy, on `cfg.Clone()`, through a helper, or after a factory returns the configuration. A separate two-file `ParsePackage` case confirms that whole-package attribution does not make the callback in another source file hold the literal.

This violates [the recipe's description](https://github.com/moderneinc/recipes-go/blob/4e26d29d5dbf9dfa698b7d8e9f61525ace74a647/recipes/style/enforce_tls_verification.go#L32-L35) and [the documented skip promise](https://github.com/moderneinc/recipes-go/blob/4e26d29d5dbf9dfa698b7d8e9f61525ace74a647/docs/github-tls-validation.md#L30-L33). The audit's narrower `none in literal` label is accurate; it cannot establish absence of a custom verifier on the configuration when used.

The native control compiles and executes the **actual emitted source**, before and after, against a local TLS server. Its custom verifier checks the leaf certificate against a trusted exact certificate. A rejecting-callback control verifies that callback rejection really fails the request. All six non-inline configuration forms produce:

| Observation | Original | Emitted |
| --- | --- | --- |
| Pinned certificate request succeeds | yes | no |
| Pinning callback calls | 1 | 0 |
| Error is `x509.UnknownAuthorityError` | no | yes |
| Rejecting callback request succeeds | no | no |
| Rejecting callback calls | 1 | 0 |

The callback written directly inside the literal is the positive hold control: it still accepts the matching certificate, rejects via the rejecting callback, and runs each callback once after the recipe.

This demonstrates a custom-verification compatibility regression, not a vulnerability in these settings. Changing a deliberate insecure option can be an intentional policy change. Neither a true setting, a successful build, nor callback presence proves exposure or safety. The blocker is that the promised hold is not enforced. A fix needs conservative handling of configurations whose custom-verification state cannot be established, including aliases/copies/escapes, or a deliberately revised and accurately bounded contract. Merely looking for callback field names elsewhere in a file would not establish configuration identity.

## P2: Audit silently omits parallel field assignments

[AuditTlsVerification, lines 127–135](https://github.com/moderneinc/recipes-go/blob/4e26d29d5dbf9dfa698b7d8e9f61525ace74a647/recipes/style/audit_tls_verification.go#L127-L135) handles `java.Assignment`; it does not handle `golang.MultiAssignment`. Both compiler-valid forms below produce zero audit rows:

```go
cfg.InsecureSkipVerify, cfg.ServerName = true, "example.com"
cfg.InsecureSkipVerify, cfg.ServerName = options() // returns (bool, string)
```

Ordinary assignment and assignment through a pointer alias each produce the expected attributed row. The parallel-assignment inputs are checked with native `go/types`, and the recipe correctly leaves all these assignment forms unchanged. The omission is in the promised inventory, not a reason to rewrite them automatically. The tuple-return setting should be represented as dynamic/unknown when its value cannot be established; silence loses a review candidate.

## Reproduce

The artifact's [independent tests](../tests/reviewtls/independent_test.go) run directly against the production code at the reviewed head. Default tests assert exact-head observations, including the two deficiencies. They do not turn those observations into acceptable behavior. `TLS_REVIEW_CONTRACT=1` additionally asserts the advertised holds/inventory and deliberately fails at this head.

```sh
# From the artifact checkout; production files are identical to 4e26d29.
GOWORK=off TLS_REVIEW_NATIVE=1 go test ./tests/reviewtls -count=1 -v

# Expected nonzero exit: seven callback cases and two assignment cases.
GOWORK=off TLS_REVIEW_CONTRACT=1 go test ./tests/reviewtls \
  -run 'TestMorgan(SeparateVerifierCounterexamples|AssignmentCoverage|CrossFileCallbackCounterexample)$' \
  -count=1 -v
```

The first command passed 57 test/subtest events with no skips. The second failed nine leaf cases (eleven failure events including two parent tests). The native suite starts local test TLS servers and compiles fourteen before/after programs in temporary modules. It does not contact consumer deployments.

## Guarantees independently checked

- Predeclared true is repaired; shadowed constants (both values), variables, parameters and cross-file constants are held. Retained boolean universe markers are checked against native compiler object identity. Shadowed false does not affect `!true`; native values are `true true false` for original, old replacement, and new replacement.
- Constant aliases, dynamic identifiers/calls, parentheses and constant expressions hold. This is deliberately narrower than evaluating every constant true expression.
- Import/type aliases and pointer-elided literals retain attribution. Source comments survive. Inline named callbacks and unresolved/shadowed nil callbacks hold; proven predeclared nil permits repair. Parenthesized nil conservatively holds.
- `_test.go` and Unix/Windows vendored paths hold with matching audit classification. A non-test integration helper is classified as production and can be changed; directory purpose does not establish Go test-file status.
- Missing builtin markers, missing config type, and both missing prevent repair. The synthetic missing-marker fixture intentionally retains the variable binding, which the audit labels `user binding`; a missing config type retains the package-qualified fallback row. Completely parse-only trees are not repaired and produce no typed audit rows. These are evidence-erasure controls, not a claim of coverage over every older persisted LST.
- Tested holds return the original pointer. Audit returns its input pointer. Changed inputs retain their original printed source, field objects and attribution; second recipe application returns the unchanged output pointer. Rewritten field expression types and predeclared operand markers agree with freshly parsed output. Native compiler checking separately validates the fixture source and emitted source.
- Configuration identity and callback limitations are tested with direct assignments, aliases, value copies, clones, helpers, factories and separate files. Successful native output compilation does not mask the demonstrated runtime regression.

The existing test suite additionally covers unrelated structs/map keys and inline `VerifyPeerCertificate`. The small AWS constant-format helper change in the actual PR diff was inspected: it adapts constant detection to the SDK's retained `Final` binding flag; its existing tests pass in the full builds. No independent AWS corpus verification is claimed.

## Build evidence and ownership boundaries

Before adding the artifact, the clean exact head passed:

1. CLI-selected compile: `mod exec recipes-go MODERNE_BUILD_TOOL_COMPILE --dry-run --json` selected Gradle `testClasses`; that task passed but has no Java sources and is not a Go compilation. Independent `GOWORK=off go build ./...` then passed.
2. CLI-selected check: the resolved Gradle `check` command with CLI skip/verification init scripts passed; 1,356 passing test/subtest events, 29 gated skips, zero failures.
3. Canonical `GOWORK=off ./gradlew build --no-daemon` under JDK 25 passed; 1,356 passing test/subtest events, 29 gated skips, zero failures. Required `TestRewrittenTreesStayAttributed` and `TestNoChangeMeansSamePointer` passed, as did native Go build and license checks.

The artifact canonical build also passed after adding the independent tests: 1,405 passing test/subtest events, 30 gated skips, zero failures; the native controls are run explicitly with `TLS_REVIEW_NATIVE=1` as above. The deliberately failing contract mode is opt-in, so a green canonical build does not contradict the blocked verdict.

Alex owns production changes, expanded corpus testing and persisted verification. The existing documentation's 30 rows / 7 repositories / 2 changed files were **not reproduced or counted as this review's verification**. No new corpus run, consumer build/delivery, merge, release, tag, whole-organization sync, extra agent, or Ruby URI retry was performed. All test and documentation additions here were hand-authored; no recipe changed production code.
