# Propagating caller contexts to HTTP requests

`UseHttpNewRequestWithContext` now connects an existing caller context to
`http.NewRequestWithContext`. The old recipe inserted `context.TODO()`, leaving
cancellation and deadlines disconnected, and incorrectly described `NewRequest`
as deprecated. `NewRequest` is still supported and wraps the context-aware
constructor with `context.Background()`.

The recipe selects the nearest function's single compiler-attributed
`context.Context` parameter. It preserves ambiguous, shadowed, reassigned,
address-taken or unattributed parameters and does not capture an outer context
across callback boundaries. A callback with its own context parameter is eligible.
The nearest loaded module must target Go 1.13 or later. Vendored, testdata and
standard generated files require owner changes. Header comments are inspected
through the LST, including CRLF, indentation and BOMs, with Go's `ast.IsGenerated`
as the test oracle. Unqualified constructors need
import-binding review; existing qualified import aliases are retained.

This deliberately changes behavior: caller cancellation, deadlines and context
values now reach the outgoing request, and a nil context becomes a construction
error. It is not a claim of arbitrary behavioral equivalence or a fix for all
context-free HTTP APIs. Request factories without a context need an API design
decision; the recipe does not invent a placeholder or add parameters.

`AuditHttpRequestContext` shares the exact plan and writes
`HttpRequestContextDecisions` without changing source or adding markers. The
transformation writes the same table. Unresolved selectors on an attributed
net/http package are reported as holds, not resolved callees. A held call is not
a vulnerability finding.

Verification includes regression tests for caller propagation, placeholder
avoidance, aliases, callbacks, shadowing, parenthesized writes and addresses,
module boundaries, comments and missing attribution. Transformed method types
match a fresh compiler parse, input trees stay immutable and a second run is
stable. The full native suite passes 1,653 tests with 29 existing gated skips.

The GitHub native corpus contains 16,623 Go files in 41 repositories and 73 module
files (plus one empty repository inventory). The typed inventory found 223 request
constructors in 18 repositories, with one eligible production call in Cosmo's MCP
GraphQL client. The remaining sites lack a context parameter or belong to vendored
or testdata sources. Cosmo's affected package builds and its three existing tests
pass before and after the generated edit. Loopback HTTP tests for cancellation
before and during a request fail on both original and old-recipe output, then
pass three times with the generated caller context under the race detector.
This validates the affected package and protocol behavior, not the whole Cosmo
application.

References:

- [NewRequest](https://pkg.go.dev/net/http#NewRequest)
- [NewRequestWithContext](https://pkg.go.dev/net/http#NewRequestWithContext)
