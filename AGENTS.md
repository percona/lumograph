# Lumograph

Lumograph is a Go command-line tool that fetches time-series data from a Percona
Monitoring and Management (PMM) / VictoriaMetrics endpoint and renders it into
high-quality PNG charts. It can also list available services and graph groups.

## Tech Stack

- **Language**: Go (see `go.mod`, currently 1.26+)
- **Logging**: `go.uber.org/zap` (structured, colored dev logger)
- **Plotting**: `gonum.org/v1/plot`
- **Fonts**: Inter (Medium/Bold) TTFs embedded via `//go:embed` (`resources/fonts/`)
- **Config generation**: `gopkg.in/yaml.v3`
- **Data source**: VictoriaMetrics / any Prometheus-compatible `query_range` API

## Architecture

Single `main` package, one file per job. Following `get-graphs` from the top:
`main.go` → `config.go` → `get_graphs.go` → `pmm.go` / `chart.go` (→ `units.go`, `time_axis.go`).

- `main.go` — entry point; dispatches commands; the short `list-groups` and `list-services`.
- `config.go` — `LumoConfig`, `loadConfig` (one flag set per command), token (flag/env),
  time range and duration parsing.
- `get_graphs.go` — the `get-graphs` command in reading order: `executeGetGraphs` (group
  loop, failure count, exit code), setup and flag validation, `renderGraphOnce` (file
  name, de-duplication, "no data" handling).
- `pmm.go` — everything that talks to PMM: shared `httpClient` (`-insecure-tls`),
  `pmmRequest` (timeout, bearer token, redacted debug dumps), `fetchServices`, concurrent
  VictoriaMetrics `query_range` requests, PromQL `$variable` substitution.
- `chart.go` — draws one chart start to finish: fonts, series, legend table, PNG, and the
  "no data" chart.
- `units.go` — how each unit is shown, on the Y axis and in the legend (kept together so
  they agree); Y-axis ticker and top.
- `time_axis.go` — X-axis ticker: clock-aligned hour or minute ticks, date labels.
- `types.go` — `GraphConfig`, `SeriesConfig`; shared with the generator.
- `errors.go` — all sentinel (static) errors, grouped by concern.
- `logger.go` — `zap` logger setup (debug toggles level/caller/stacktrace); shared with the generator.
- `rebuild-config.go` — `//go:build ignore` generator (run via `go generate`).
- `lumographs.go` — **generated** (`// DO NOT EDIT`); `LumoGraphs map[string][]GraphConfig`.

## Subcommands

Run `lumograph <command> -h` for the full flag list.

- **`get-graphs`** — renders charts for a service. Key flags: `-endpoint`, `-service`
  (required), `-groups` (comma-separated, required), plus optional `-node`,
  `-cluster-name`, `-database`, `-replset`, `-outdir`, `-interval` (default `5m`,
  must be shorter than the time range), `-start`, `-end`, `-last` (e.g. `12h`; not with
  `-start`/`-end`), `-token`, `-debug`, `-insecure-tls`.
- **`list-groups`** — prints available graph groups to stdout.
- **`list-services`** — lists PMM services (grouped by type, sorted) to stdout.
  Flags: `-endpoint`, `-token`, `-debug`, `-insecure-tls`.

### Tokens & environment variables

`-token` may be supplied via the `PMM_TOKEN` environment variable instead of the
flag (`get-graphs` / `list-services`); providing both is an error.

## Graph configuration & code generation

`lumographs.go` is generated from the YAML files in `resources/graphs/`
(`os`, `mysql`, `pgsql`, `mongo`, `valkey`). Each YAML dashboard declares a
`groups:` list and the graph titles to pull; the generator downloads the pinned
upstream PMM Grafana dashboard JSON, extracts each graph's PromQL, and writes the
native Go structs. A graph may belong to multiple groups and is emitted under each
group key in `LumoGraphs`.

Regenerate after editing YAML (requires network to reach GitHub):

```bash
go generate ./...
```

PromQL expressions use placeholders interpolated at query time (see
`substituteVariables` in `pmm.go`): `$service_name`, `$ns_service_name`,
`$interval`, `$node_name`, `$cluster`, `$replication_set`, `$set`, `$rs_nm`,
`$database`, `$secondary` (always `.*`).

## Development Conventions

- **Errors**: define static sentinel errors in `errors.go`; wrap with `%w`
  (`fmt.Errorf("%w: %w", ErrX, err)`). No dynamic `errors.New`/`fmt.Errorf`
  without a wrapped sentinel (enforced by `err113`). Exempt: the generator
  `rebuild-config.go` (`//go:build ignore`, not linted) keeps its own errors.
- **Fatal exits**: return errors up the stack; let the top-level `execute*` /
  `main` path call `zap.S().Fatal*`. Avoid fatal calls deep in the stack.
- **Logging vs. output**: diagnostics/logs go to **stderr** via `zap`; machine-
  readable command output (e.g. `list-*`) goes to **stdout** so it can be piped.
- **HTTP**: call the PMM API through `pmmRequest`; don't build requests by hand.
  Any other request uses the shared `httpClient`, a context timeout and
  `http.NewRequestWithContext`.
- **Formatting**: `gofmt` / `goimports` clean.
- **Linting**: must pass `golangci-lint run ./...` with zero issues (config in
  `.golangci.yaml`; note `cyclop` max complexity 15 and `gocritic` enable-all).
- **Simplicity**: keep files focused; prefer idiomatic, minimal-dependency code.

## Common Commands

```bash
go build -o lumograph .        # build
golangci-lint run ./...        # lint (must be clean)
go generate ./...              # regenerate lumographs.go from upstream PMM
```
