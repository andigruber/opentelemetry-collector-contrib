# Planning Document: Profiles-to-Metrics Connector

## Goal

Implement a **connector** (profiles -> metrics pipeline) that aggregates OTel profile samples
into OTLP metrics, where the collapsed stack trace is a dimension (attribute) and the sample
value is the measurement. This enables flamegraph-style analysis, top-function dashboards,
and alerting using any metrics backend -- even those with no native profile support.

---

## Why Metrics (Complementary to Profiles-to-Logs)

| Signal | Strength | Weakness |
|--------|----------|----------|
| Logs (profilestologs) | Lossless, every sample preserved | No native aggregation; query-time flamegraphs are expensive |
| **Metrics (this connector)** | Pre-aggregated; cheap dashboards, alerts, top-N views | Lossy -- individual observations are collapsed; cardinality must be controlled |

The two connectors are complementary. Use logs for full-fidelity archival, metrics for
operational visibility.

---

## The Cardinality Problem

A single profiling session can produce **tens of thousands of unique stack traces**. Emitting
each as a distinct metric series would overwhelm most metrics backends (Prometheus, Mimir,
Cortex, etc. typically struggle above ~100k active series per service).

This connector solves cardinality with two mechanisms:

1. **Top-N filtering** -- only emit the N stacks with the highest aggregated value.
2. **Stack truncation** -- limit stack depth to reduce combinatorial explosion.

---

## Top-N Approach: Detailed Design

### What "Top" Means

"Top" is defined by **total aggregated sample value within the current batch**. Given a batch
of profile data arriving at `ConsumeProfiles()`:

1. **Accumulate**: For every sample, resolve its collapsed stack string (same algorithm as
   profilestologs). Use the stack string as a map key. Sum the sample's value(s) into that
   key's running total.

2. **Rank**: After processing all samples in the batch, sort stacks by descending total value.

3. **Emit top N**: Emit one metric data point per stack for the top `N` stacks (configurable,
   default 100). Each data point has:
   - The stack string as an attribute (`profile.stack`)
   - The leaf function as a separate attribute (`profile.leaf_function`) for easy grouping
   - The aggregated value as the metric value

4. **"Other" bucket** (optional, enabled by default): Emit one additional data point with
   `profile.stack = "(other)"` whose value is the sum of all stacks NOT in the top N. This
   preserves total-value accuracy even when individual stacks are dropped.

### Why Per-Batch, Not Stateful Across Batches

Maintaining a stateful top-N across batches would require:
- Unbounded memory for tracking all stacks seen
- Complex expiration/eviction logic
- Difficulty with delta vs cumulative temporality

Instead, each `ConsumeProfiles()` call is self-contained: accumulate, rank, emit. The
downstream metrics backend handles cross-batch aggregation naturally (e.g. summing delta
counters over time). This keeps the connector stateless and simple.

If users need global top-N across time, they query their metrics backend:
`topk(10, sum by (profile_stack) (profile_cpu_nanoseconds_total))`.

### Multiple Sample Types

A single `Profiles` batch may contain profiles with different `SampleType` values (e.g.
`cpu/nanoseconds` and `alloc_objects/count`). The connector maintains **separate top-N
rankings per sample type**, since comparing CPU nanoseconds to allocation counts is
meaningless.

Each sample type produces its own metric name (see Metric Naming below).

---

## Stack Truncation

To further control cardinality, stacks can be truncated from the **root side** (keeping the
leaf frames that are most informative for hotspot analysis):

```
# Original (root -> leaf):
main;http.Server.Serve;net/http.(*ServeMux).ServeHTTP;myapp.handleRequest;db.Query

# max_stack_depth: 3 (keep 3 deepest/leaf frames):
...;myapp.handleRequest;db.Query
```

Root truncation is preferred because:
- Leaf frames identify the actual hotspot (where CPU/memory is spent)
- Root frames (main, runtime init, etc.) are common across most stacks and add no
  discriminating value
- Truncating from root collapses many similar deep stacks into the same key, which is
  exactly the aggregation we want

The `...` prefix signals truncation in the stack string attribute value.

---

## Metric Naming

The metric name is derived from the profile's `SampleType`:

```
profile.<type>.<unit>
```

Examples:
- `SampleType{type:"cpu", unit:"nanoseconds"}` -> `profile.cpu.nanoseconds` (Sum, monotonic)
- `SampleType{type:"alloc_objects", unit:"count"}` -> `profile.alloc_objects.count` (Sum, monotonic)
- `SampleType{type:"inuse_space", unit:"bytes"}` -> `profile.inuse_space.bytes` (Gauge)

If type or unit is empty, the empty segment is replaced with `unknown`:
- `SampleType{type:"", unit:""}` -> `profile.unknown.unknown`

### Metric Type Selection

| Config `metric_type` | OTLP Metric | Use case |
|----------------------|-------------|----------|
| `sum` *(default)* | Sum (delta, monotonic) | CPU time, allocation counts -- values that accumulate |
| `gauge` | Gauge | In-use memory, goroutine counts -- point-in-time snapshots |

The user chooses based on the semantics of their profile data. The connector does not
auto-detect.

---

## Aggregation Granularity Options

The `aggregation_key` config controls what dimensions define a unique series beyond the
stack itself:

| `aggregation_key` | Dimensions per data point | Cardinality | Use case |
|-------------------|--------------------------|-------------|----------|
| `stack` *(default)* | stack only | Lower | "Where is CPU spent across my service?" |
| `stack_and_profile_attributes` | stack + profile/sample attributes | Higher | "Where is CPU spent, broken down by endpoint/request type?" |

With `stack_and_profile_attributes`, profile-level and sample-level `AttributeIndices` are
resolved and added as metric attributes (same resolution logic as profilestologs). Sample
attributes win on collision with profile attributes.

---

## Mapping: Profile -> Metric Data Points

### Accumulation (per ConsumeProfiles call)

```
accumulators = map[sampleTypeKey]map[stackKey]*accumEntry

For each ResourceProfiles -> ScopeProfiles -> Profile:
  sampleType = resolve Profile.SampleType
  For each Sample:
    stack = resolveStack(Sample.StackIndex)  // truncated if configured
    key = buildKey(stack, attributes?)       // depends on aggregation_key
    totalValue = sum(Sample.Values)          // if empty, count timestamps
    accumulators[sampleType][key].value += totalValue
    accumulators[sampleType][key].count += 1

For each sampleType:
  Sort entries by value descending
  Emit top N as data points
  Emit "other" bucket if enabled
```

### Output Structure

One `pmetric.Metrics` per `ConsumeProfiles()` call:

- One `ResourceMetrics` per distinct input `Resource`
- One `ScopeMetrics` per distinct input `Scope`
- One `Metric` per sample type (named `profile.<type>.<unit>`)
- N+1 data points per metric (top N + optional "other")

### Data Point Attributes

| Attribute | Type | Value | Always |
|-----------|------|-------|--------|
| `profile.stack` | string | Collapsed stack (root->leaf, truncated if configured) | Yes |
| `profile.leaf_function` | string | Last frame in the stack (the hotspot) | Yes |
| `profile.stack.depth` | int64 | Number of frames in the resolved stack | When `include_metadata: true` |
| `profile.stack.truncated` | bool | Whether the stack was truncated | When truncation applied |
| `profile.sample.count` | int64 | Number of raw samples aggregated into this data point | When `include_metadata: true` |
| *(profile/sample attrs)* | *(varies)* | From `AttributeIndices` | When `aggregation_key` includes attributes |

### Timestamp

- `StartTimestamp`: earliest `Profile.Time` in the batch for this resource/scope
- `Timestamp`: latest `Profile.Time` + `Profile.DurationNano` in the batch

---

## Configuration Schema

```yaml
connectors:
  profilestometrics:
    # Number of top stacks to emit per sample type. Default: 100.
    top_n: 100

    # Include an "(other)" bucket summing all stacks outside top N. Default: true.
    include_other_bucket: true

    # Maximum stack depth (frames). 0 = unlimited. Default: 0.
    # Truncation removes root frames, keeping leaf frames.
    max_stack_depth: 0

    # Metric type: "sum" (delta, monotonic) or "gauge". Default: "sum".
    metric_type: sum

    # What dimensions define a unique series:
    #   "stack" or "stack_and_profile_attributes". Default: "stack".
    aggregation_key: stack

    # Include metadata attributes (sample count, stack depth). Default: false.
    include_metadata: false
```

---

## Component Identity

| Property | Value |
|----------|-------|
| Type | `profilestometrics` |
| Class | `connector` |
| Stability | `alpha` (profiles signal is alpha) |
| Module path | `github.com/open-telemetry/opentelemetry-collector-contrib/connector/profilestometricsconnector` |

---

## File / Directory Layout

```
connector/profilestometricsconnector/
  doc.go
  config.go                    <- Config struct + Validate()
  factory.go                   <- NewFactory()
  connector.go                 <- Connector impl + ConsumeProfiles()
  aggregator.go                <- Per-batch accumulation + top-N selection
  stack.go                     <- Stack resolution (shared logic with profilestologs)
  attributes.go                <- Attribute resolution (shared logic with profilestologs)
  config_test.go
  aggregator_test.go
  connector_test.go
  metadata.yaml
  internal/metadata/
  go.mod / go.sum
  Makefile
  README.md
  docs/
    profiles-to-metrics-plan.md  <- this file
```

Note: `stack.go` and `attributes.go` logic is identical to `profilestologsconnector`. In
Phase 1, these can be copied. A future refactor could extract shared code into an
`internal/profileutil` package.

---

## Key Dependencies

Same as profilestologs, plus:

| Module | Usage |
|--------|-------|
| `go.opentelemetry.io/collector/pdata/pmetric` | Output data model |
| `go.opentelemetry.io/collector/consumer` | `consumer.Metrics` |

---

## Implementation Phases

### Phase 1 -- Scaffold
- [ ] Create `connector/profilestometricsconnector/` directory and Go module
- [ ] Write `metadata.yaml` and generate metadata package
- [ ] `factory.go` with `NewFactory()` using `xconnector.WithProfilesToMetrics`
- [ ] `config.go` with all config fields and validation
- [ ] Register module in `versions.yaml`

### Phase 2 -- Core Aggregation
- [ ] `stack.go` + `attributes.go` (reuse from profilestologs)
- [ ] `aggregator.go`: batch accumulation, top-N selection, "other" bucket
- [ ] `connector.go`: `ConsumeProfiles()` -> accumulate -> emit `pmetric.Metrics`

### Phase 3 -- Tests
- [ ] Top-N: verify only top N stacks emitted, sorted correctly
- [ ] "Other" bucket: verify sum of remaining stacks
- [ ] Stack truncation: root frames removed, `...` prefix
- [ ] Multiple sample types: separate metrics and separate top-N per type
- [ ] Aggregation key modes: stack-only vs stack+attributes
- [ ] Gauge vs Sum metric type output
- [ ] Edge cases: empty stacks, zero values, single sample
- [ ] Full integration test

### Phase 4 -- Polish
- [ ] README.md with examples
- [ ] Benchmarks
- [ ] Consider extracting shared profilestologs code into internal package

---

## Example Output

**Input**: 5 profile samples, `SampleType{type:"cpu", unit:"nanoseconds"}`, `top_n: 2`:

| Stack | Total Value |
|-------|-------------|
| `main;server.Serve;handler.Process;db.Query` | 90000000 |
| `main;server.Serve;handler.Process;json.Marshal` | 50000000 |
| `main;server.Serve;handler.Auth` | 10000000 |
| `main;runtime.GC` | 5000000 |
| `main;server.Serve;handler.Process;log.Write` | 3000000 |

**Output**: metric `profile.cpu.nanoseconds` with 3 data points:

```
Metric: profile.cpu.nanoseconds (Sum, delta, monotonic)

DataPoint 1:
  Attributes:
    profile.stack          = "main;server.Serve;handler.Process;db.Query"
    profile.leaf_function  = "db.Query"
  Value: 90000000

DataPoint 2:
  Attributes:
    profile.stack          = "main;server.Serve;handler.Process;json.Marshal"
    profile.leaf_function  = "json.Marshal"
  Value: 50000000

DataPoint 3:
  Attributes:
    profile.stack          = "(other)"
    profile.leaf_function  = "(other)"
  Value: 18000000    # 10M + 5M + 3M
```

---

## Comparison: When to Use Which Connector

| Question | profilestologs | profilestometrics |
|----------|---------------|-------------------|
| "Show me every sample with its exact timestamp and trace link" | Yes | No |
| "What are the top 10 hottest code paths in the last hour?" | Expensive query | Native top-N |
| "Alert when db.Query exceeds 30% of CPU" | Complex | `profile.leaf_function="db.Query"` threshold alert |
| "Build a flamegraph from raw data" | Yes (reconstruct from logs) | No (stacks are flat strings, no parent-child) |
| "Dashboard: CPU breakdown by code path over time" | Slow | Native time-series |
| Cardinality concern | None (logs are unindexed by default) | Controlled via top_n + truncation |
