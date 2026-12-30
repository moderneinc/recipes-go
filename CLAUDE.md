# recipes-go

OpenRewrite recipes for Go codebases — code quality, migration, and remediation.

## Project Structure

The Go module lives at the repository root (module path `github.com/moderneinc/recipes-go`) so that a single plain `vX.Y.Z` tag serves the Go module proxy — no subdirectory-prefixed tag is needed.

- `activate.go` — Registers every recipe with the catalog; `recipes/activate.go` holds the per-category registrations
- `recipes/` — Recipe implementations by category (simplification, redundancy, style, performance, error handling, naming, migration)
- `diagnostic/` — The staticcheck and golangci-lint check IDs, and the `HasMappings` interface a recipe implements to claim one
- `tests/` — xunit-style tests by category
- `deck/` — Standalone HTML slide deck and technical write-up

## Building & Testing

```bash
./gradlew build              # Canonical entry point — builds + tests Go modules + checks license
go test ./... -count=1       # Run all tests directly
go test ./tests/redundancy/  # Run specific category
```

### Sweeping every recipe over real repositories

`TestParseRealRepos` runs all registered recipes over upstream Go projects, checking that none panics or emits output that fails to reparse or reprint. It reaches the network and is excluded from `./gradlew build`, so run it by hand — after adding a recipe, and before a release:

```bash
REALWORLD_REPOS=1 go test ./tests/ -run TestParseRealRepos -count=1 -v
```

The repositories and their pinned revisions are `realWorldRepos` in `tests/validation_test.go`. Each is fetched shallow into `build/realworld/<owner>/<repo>@<sha>/` and reused across runs; bumping a pin fetches afresh. Findings are informational — only panics and unusable output fail the test.

### Tests that type a fixture against a module

Most tests type their fixture from the sources in it. A few need a real type from
a dependency — `TestMigrateAdjunctFileFollowsShapes` covers a file that holds SDK
values without importing the SDK, so only the parse-time type identifies them.
The parser reads such a module out of `$GOMODCACHE`, which a clean CI checkout has
nothing in, so those tests are gated and skip by default:

```bash
MODULE_CACHE_TESTS=1 go test ./tests/migration/awssdkv2/ -count=1
```

Prime the cache first if it is cold: `go mod download github.com/aws/aws-sdk-go@v1.55.8`
from a scratch module.

### Building migrated modules

`RewriteRun` compares printed text, so it cannot tell whether migrated output
compiles or whether go.mod and go.sum suffice. `tests/migration/awssdkv2/compile_test.go`
migrates small modules on disk and runs `go build` on the result: as migrated,
after `go mod download all`, and after `go mod tidy`. They fetch modules, so they are gated:

```bash
COMPILE_TESTS=1 go test ./tests/migration/awssdkv2/ -run TestMigrated -count=1 -v
```

`TestMigrateRealWorldAwsRepos` does the same for the corpus repositories on
aws-sdk-go v1, reporting what migrated, what was held back and whether it
builds. It reads the checkouts `TestParseRealRepos` fetches, so run that first.

The v2 module versions, indirect requirements and go.sum hashes the migration
writes come from `zz_modules_gen.go`, and the v1 service names a migrated request
handler still reports from `zz_service_names_gen.go`. The per-service manifests in
`awsmanifest/data/` are generated from the v1 and v2 sources at those pinned
versions. `go generate ./recipes/migration/awssdkv2/` refreshes all three; to add
a service, write its manifest first with
`go run ./internal/genmanifest <service>` from `recipes/migration/awssdkv2`, then
run `go generate` and the gated tests. `go run ./internal/genmanifest -check`
reports any manifest that differs from what the generator derives.

## Releasing

Tag-triggered. Push a `vX.Y.Z` (or `vX.Y.Z-rc.N`) tag from `main` and `.github/workflows/publish.yml` runs the shared `openrewrite/gh-automation` `publish-gradle.yml` workflow, which builds and tests the tagged commit. Nothing is published from there: the Go module is served from `proxy.golang.org` as soon as the tag exists. No Maven artifact is published either, as it would hold no recipes; the workflows don't forward the Code Genome Project AWS keys that the Maven publish needs.

The Go-side dependency on `github.com/openrewrite/rewrite/rewrite-go` requires upstream to have a matching `rewrite-go/vX.Y.Z` tag pushed on `openrewrite/rewrite`. Go's semantic-import-versioning rule means upstream tags must stay at `v0.x.y` or `v1.x.y` unless the module path is bumped to `/v2`+.

## Cross-repo Development with rewrite-go

For local cross-repo dev, re-add the `replace` directive to the root `go.mod`:

```
replace github.com/openrewrite/rewrite/rewrite-go => ../../openrewrite/rewrite/rewrite-go
```

The path is relative to the `go.mod` holding it, so a worktree under `.worktrees/<name>/` sits two levels deeper and an absolute path is easier. It's removed from the committed `go.mod` so CI can resolve the dep from the Go module proxy — don't commit the replace back.

### Full dev loop (recipes-go → rewrite-go → CLI)

When changing the rewrite-go RPC/parser/visitor layer alongside recipes:

```bash
# 1. Edit rewrite-go (parser, RPC, visitors, etc.)
#    at ../../openrewrite/rewrite/rewrite-go/pkg/

# 2. Run rewrite-go integration tests
cd ../../openrewrite/rewrite
./gradlew :rewrite-go:integTest

# 3. Recipe unit tests pick up rewrite-go changes automatically via replace directive
go test ./... -count=1

# 4. To test through the CLI (mod build / mod run), publish rewrite-go and rebuild the fat jar
cd ../../openrewrite/rewrite
./gradlew :rewrite-go:publishToMavenLocal
cd ../../moderneinc/moderne-cli
./gradlew :mod:devFatJar --offline

# 5. Build LSTs and run recipes via CLI
java -jar mod/build/libs/mod-*-dev-fat.jar build /path/to/go-repo --no-download
java -jar mod/build/libs/mod-*-dev-fat.jar run /path/to/go-repo --recipe <RecipeName>
```

Go is not in the default CLI build pipeline. Configure `~/.moderne/cli/moderne.yml`:

```yaml
build.steps:
  - type: go
```

## License

Moderne Proprietary. Hand-written source files carry the single-line header:
```
Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
```

`licenseGo` in `build.gradle.kts` checks them, excluding generated files, which carry a `DO NOT EDIT` banner and would lose the header on regeneration.

## Writing Go Recipes

The `writing-go-recipes` skill in `.claude/skills/` is the guide: recipe and scanning-recipe structure, templates and type attribution, the Go-specific AST shapes, when a rewrite is unsafe, and the testing conventions. Invoke it before writing or changing a recipe.

Two gates a recipe has to clear before it is done, both cheap to forget:

- `TestRewrittenTreesStayAttributed` (`tests/attribution_test.go`) — fails on a call the recipe emitted without the type a parsed one would carry. `RewriteRun` compares printed source, so nothing else catches it.
- `TestNoChangeMeansSamePointer` (`tests/identity_sweep_test.go`) — fails when a recipe rebuilds a tree it did not change, which `RewriteRun` only catches where a no-change test happens to exist.

<!-- prethink-context -->
## Moderne Prethink Context

This repository contains pre-analyzed context generated by [Moderne Prethink](https://docs.moderne.io/user-documentation/recipes/prethink). Prethink extracts structured knowledge from codebases to help you work more effectively. The context files in `.moderne/context/` contain analyzed information about this codebase.

**IMPORTANT: Before exploring source code for architecture, dependency, or data flow questions:**
1. ALWAYS check `.moderne/context/` files FIRST
2. Do NOT spawn Explore agents or read many source files to answer an architecture question the CSV context already answers
3. NEVER read entire CSV files - use SQL queries to retrieve only the rows you need

**IMPORTANT: Before writing new code that others could share, such as a utility, helper or wrapper, search for existing shared code:**
1. Query the context tables for it first, such as a table of shared code and what uses it
2. Then search the source files for it by name and by what it does. Searching source for this purpose is expected, not a last resort
3. A missing row does NOT prove that nothing exists. Tables are limited, filtered or incomplete, so check the source before deciding that code has to be written

**Prethink context is cheap to read — read MORE of it rather than less. The "do not explore broadly" rule applies to architecture questions the context can answer, NOT to searching for existing code before you write new code.**

For cross-cutting questions (data flow, deletion, dependencies between services), query the relevant
context files in parallel on the first turn.

Only files that exist in this repository are listed:
- `.moderne/context/class-quality-metrics.csv` — Class quality metrics
- `.moderne/context/code-smells.csv` — Code smells
- `.moderne/context/coding-conventions.csv` — Coding conventions
- `.moderne/context/dependency-list-report.csv` — Dependency report
- `.moderne/context/error-handling-patterns.csv` — Error handling patterns
- `.moderne/context/dependency-usage.csv` — Dependency usage
- `.moderne/context/method-quality-metrics.csv` — Method quality metrics
- `.moderne/context/package-quality-metrics.csv` — Package quality metrics
- `.moderne/context/project-metadata.csv` — Project metadata
- `.moderne/context/test-mapping.csv` — Test mapping
- `.moderne/context/test-gaps.csv` — Test gaps
- `.moderne/context/test-quality-issues.csv` — Test quality issues

Do NOT stop after reading a single context file when others are clearly relevant.

### Available Context

| Context | Description | Details |
|---------|-------------|--------|
| Architecture | System Diagram | [`architecture.md`](.moderne/context/architecture.md) |
| Class Quality Metrics | Per-class cohesion, coupling, and complexity measurements | [`class-quality-metrics.md`](.moderne/context/class-quality-metrics.md) |
| Code Smells | Detected design problems with severity and evidence | [`code-smells.md`](.moderne/context/code-smells.md) |
| Coding Conventions | Naming patterns, import organization, and coding style | [`coding-conventions.md`](.moderne/context/coding-conventions.md) |
| Dependencies | Project dependencies including transitive dependencies | [`dependencies.md`](.moderne/context/dependencies.md) |
| Error Handling | Exception handling strategies and logging patterns | [`error-handling.md`](.moderne/context/error-handling.md) |
| Library Usage | How external libraries and frameworks are used | [`library-usage.md`](.moderne/context/library-usage.md) |
| Method Quality Metrics | Per-method complexity and quality measurements | [`method-quality-metrics.md`](.moderne/context/method-quality-metrics.md) |
| Package Quality Metrics | Per-package coupling, stability, and dependency cycle analysis | [`package-quality-metrics.md`](.moderne/context/package-quality-metrics.md) |
| Project Identity | Build system coordinates, names, and module structure | [`project-identity.md`](.moderne/context/project-identity.md) |
| Test Coverage | Maps test methods to implementation methods they verify | [`test-coverage.md`](.moderne/context/test-coverage.md) |
| Test Gaps | Public non-trivial methods lacking test coverage | [`test-gaps.md`](.moderne/context/test-gaps.md) |
| Test Quality | Test quality issues that may cause flakiness or silent failures | [`test-quality.md`](.moderne/context/test-quality.md) |

### Is the context current?

The context was generated from the sources as of the last commit that changed `.moderne/context/`. Find it with `git log -1 --format=%H -- .moderne/context`, then run `git diff --stat <that commit>..HEAD -- . ':!.moderne'` and treat context for files changed since as possibly stale. If the `git log` command prints nothing, `.moderne/context/` has not been committed (it may be gitignored), so there is no commit to compare with: treat the context as possibly stale and check the source before relying on it.

### Querying Context Files

For .md context files: Read the full file in a single view call. Never grep it progressively.

For .csv context files: Query with DuckDB, SQLite, or grep (from most to least preference).

A large table may be split into pages named `<name>.csv`, `<name>-002.csv`, `<name>-003.csv`, and so on, each a standalone CSV with its own header row. Always query the whole table with the glob `<name>*.csv` (the table's `.md` file lists every page). DuckDB and grep accept the glob directly, and DuckDB skips the repeated per-page header; for SQLite, import each page.

Upfront parallel reads: At the start of any architecture question, read all relevant context files in parallel rather than discovering which ones matter through iteration.

Use SQL to query CSV files efficiently. This returns only matching rows instead of loading entire files. Try these in order based on availability:

#### Option 1: DuckDB (Preferred)
DuckDB can query CSV files directly with no setup:

```bash
# The *.csv glob reads every page of a split table; <table> and <Column name> come from the .md file
duckdb -c "SELECT * FROM '.moderne/context/<table>*.csv' WHERE \"<Column name>\" LIKE '%keyword%' LIMIT 20"
```

#### Option 2: SQLite
Import CSV into memory and query (available on most systems):

```bash
sqlite3 :memory: -cmd ".mode csv" -cmd ".import .moderne/context/<table>.csv t" \
  "SELECT * FROM t WHERE [<Column name>] LIKE '%keyword%'"
```

For a split table, import each page into the same table; the first `.import` takes the header as column names, and each later page needs `--skip 1` to drop its repeated header. DuckDB's glob is simpler for paginated tables.

#### Option 3: Grep (Last Resort)
If SQL tools are unavailable, use grep. Note this loads more content into context:

```bash
grep -i "keyword" .moderne/context/<table>*.csv
```

**Note:** Column names with spaces require quoting - use double quotes in DuckDB (`"Column name"`) or square brackets in SQLite (`[Column name]`).

### Usage Pattern
1. Read the `.md` file to understand the schema and available columns
2. Query the `.csv` with DuckDB or SQLite to get only the rows you need
3. Only explore source for an architecture question if the context doesn't answer it, and always search it for existing code before you write new code

When citing Moderne Prethink context, mention Moderne Prethink as the source (e.g., "Based on the architecture context from Moderne Prethink..." or "Based on the test coverage mapping from Prethink, this method is tested by...").
<!-- /prethink-context -->