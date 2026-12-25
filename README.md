# branchcov

`branchcov` computes **branch coverage (C1)** for Go projects from a classic
`go test -coverprofile` file.

Go's native tooling only reports **statement coverage (C0)**. `branchcov` adds
the missing branch metric: it combines the counters of a coverage profile with
the abstract syntax tree of the analysed sources and derives, for every branch
point, which of its possible outcomes were actually taken.

```
=========================================================
 Coverage report  (C0 = statement/line, C1 = branch)
=========================================================
 C0  statement coverage :  95.55%  (472/494 statements)
 C1  branch coverage    :  94.21%  (228/242 branch outcomes)
     (14 outcomes not decidable by the counters, excluded)
```

## Installation

```bash
go install github.com/rkrakhofer/branchcov@latest
```

Or build from a checkout: `make build` (see [Development](#development)).

## Usage

```bash
go test ./... -count=1 -covermode=atomic -coverprofile=coverage.out
branchcov coverage.out .
```

The second argument is the module root – the directory that holds the `go.mod`
of the analysed module. It is used to map the import paths inside the profile
back to the source files on disk.

### Flags

| Flag | Description |
|---|---|
| `-json` | Write the report as JSON instead of text. |
| `-fail-under-c0 <pct>` | Exit with code 1 when the statement coverage is below `pct`. |
| `-fail-under-c1 <pct>` | Exit with code 1 when the branch coverage is below `pct`. |
| `-version` | Print the version and exit. |

Exit codes: `0` success, `1` error (unreadable profile, failed threshold),
`2` wrong invocation.

### CI example

```bash
go test ./... -count=1 -covermode=atomic -coverprofile=coverage.out
branchcov -fail-under-c1 80 -fail-under-c0 90 coverage.out .
```

## How the branch coverage is derived

Go's coverage instrumentation splits every function into *basic blocks*. A
block is a source range with a counter that is incremented whenever the block
is entered. `branchcov` combines those counters with the AST:

**`if` statement**

```
condCount  = counter of the block containing the condition
trueCount  = counter of the block containing the first statement of the body
falseCount = counter of the else body, or condCount - trueCount if there is
             no else branch
```

Outcomes: `condition true` (trueCount > 0), `condition false` (falseCount > 0).
An `else if` chain is analysed as a chain: the else-if condition gets its own
block, the else branch of the outer `if` is the else-if condition itself.

**`for` / `range` loop**

```
headerCount = counter of the block containing the loop header
              (= the number of times the loop was entered)
bodyCount   = counter of the block containing the first statement of the body
              (= the total number of iterations over all entries)
```

Outcomes: `body executed` (bodyCount > 0), `zero iterations`.

Because the counters are aggregated, the distribution of the iterations over
the entries is unknown. `zero iterations` can therefore only be decided when

* the loop was never reached,
* the loop was entered but never iterated, or
* the loop was entered exactly once and iterated – then it definitely did not
  iterate zero times.

In all other cases the outcome is *not decidable*; such outcomes are excluded
from the C1 denominator and reported separately as
`outcomes not decidable by the counters`.

A conditionless `for {}` has no loop condition and therefore no
`zero iterations` outcome — only `body executed`.

**`switch` / `type switch` / `select`**

One outcome per clause (`case "a"`, `default`, `case int`, `recv`, `send …`),
covered when the clause's coverage counter is greater than 0. Go emits a
zero-statement counter block after the colon of an empty clause, so even
`case 1:` with an empty body is measurable.

A construct without a `default` clause gets the additional outcome
`no clause matched` (`no clause ready` for a `select`), which is covered when
the construct was entered more often than the sum of its clause counters. In
a `switch` with `fallthrough`, one entry can increment several clause counters;
if the sum therefore reaches the entry counter, `no clause matched` is reported
as *not decidable* rather than falsely as "not covered".

### What is *not* measurable

The short-circuit branches of `&&` and `||` cannot be measured: Go's coverage
instrumentation does not create separate blocks for them, so there is no
counter that could tell whether the right hand side was evaluated.

## Project layout

```
main.go                     CLI entry point (testable run() function)
internal/profile/           parser for "go test -coverprofile" files
internal/analyzer/          AST analysis, C1 derivation, file resolution
internal/report/            text and JSON rendering of the result
internal/analyzer/testdata/sample/   fixture module used by the tests
```

## Development

```bash
make build          # build ./branchcov
make linux          # static linux/amd64 binary
make linux-arm64    # static linux/arm64 binary
make windows        # windows/amd64 binary
make test           # go test ./... with coverage profile
make cover          # branch coverage report of branchcov itself
make clean
```

The tests include an end-to-end test: the fixture module in
`internal/analyzer/testdata/sample` is compiled with `go test -coverprofile`
and the resulting profile is analysed. The test asserts the exact branch
outcomes of the fixture, not a percentage, so it does not break when Go
changes its instrumentation.

## Requirements

* Go 1.26 or newer (the tests build the fixture module with the local
  toolchain; they are skipped when no `go` binary is found).

## Related tools

Go's native `go test -cover` still reports statement coverage only. A few
third-party tools address the missing branch/decision view:

| Tool | Approach | Difference to `branchcov` |
|---|---|---|
| [rillig/gobco](https://github.com/rillig/gobco) (BSD-2-Clause) | Source-to-source instrumentation of boolean expressions; re-runs the tests | Condition coverage (e.g. "condition X was true but never false"), custom conditions via `_ = x > 50`; no `select`, no C1 percentage from an existing profile |
| [shrydev2020/gomcdc](https://github.com/shrydev2020/gomcdc) (MIT) | AST instrumentation + own test run; 11 metrics up to MC/DC | Much broader safety/MC/DC scope, requires Go 1.26 and compiler-aware instrumentation instead of post-processing a `coverprofile` |
| [keyskey/gobce](https://github.com/keyskey/gobce) (no license) | Coverprofile + AST/CFG analysis | Closest in spirit, but reports an *estimated* C1 and has no license |

`branchcov`'s niche is deriving C1 purely from an **already existing**
`coverprofile` – without rewriting sources, re-running tests, or adding custom
condition syntax. A fuller comparison is in
[docs/EXISTING_SOFTWARE.md](docs/EXISTING_SOFTWARE.md).

## Coverage of branchcov itself

```bash
make test && make cover
```

```
 C0  statement coverage :  96.93%  (473/488 statements)
 C1  branch coverage    :  94.81%  (292/308 branch outcomes)
```

The remaining uncovered outcomes are defensive code that cannot be reached with
valid Go (e.g. the `default:` branch of a type switch over the AST node types of
a clause list, which can only ever hold `CaseClause` or `CommClause`).

## License

MIT – see [LICENSE](LICENSE).
