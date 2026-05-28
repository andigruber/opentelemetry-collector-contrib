# Profiles-to-Metrics Connector

| Status | |
|--------|-----------|
| Stability | [alpha]: profiles_to_metrics |
| Distributions | [] |

[alpha]: https://github.com/open-telemetry/opentelemetry-collector/blob/main/docs/component-stability.md#alpha

The `profilestometrics` connector aggregates OTel profile samples into OTLP counter
metrics. Each unique stack trace becomes a metric data point with the collapsed stack
as a dimension, and the sample value as the measurement.

This enables flamegraph-style "top code paths" dashboards, alerting on hot functions,
and CPU/memory breakdown views in any metrics backend -- even those with no native
profile support.

## How It Works

For each incoming batch of profiles:

1. **Accumulate**: Every sample's stack is resolved into a collapsed string
   (`root;caller;...;leaf`). Values are summed per unique stack string, grouped by
   sample type (e.g. `cpu/nanoseconds`, `alloc_objects/count`).
2. **Rank**: Stacks are sorted by total value descending.
3. **Emit top N**: Only the top `top_n` stacks (by value) are emitted as metric data
   points. An optional `(other)` bucket sums everything outside top N.

This keeps cardinality bounded while preserving the most actionable profiling data.

## Metric Output

Each sample type produces one Sum metric:

- **Name**: `profile.<type>.<unit>` (e.g. `profile.cpu.nanoseconds`)
- **Type**: Sum (delta, monotonic)
- **Data points**: top N stacks + optional `(other)` bucket

### Data Point Attributes

| Attribute | Type | Description |
|-----------|------|-------------|
| `profile.stack` | string | Collapsed stack trace (root->leaf, semicolon-separated) |
| `profile.leaf_function` | string | The leaf (hotspot) function name |

When `include_profile_attributes: true`, profile-level and sample-level attributes from
the OTel profile are also added as data point attributes.

## Configuration

```yaml
connectors:
  profilestometrics:
    # Number of top stacks to emit per sample type. Default: 100. Must be >= 1.
    top_n: 100

    # Emit an "(other)" bucket summing all stacks outside top N. Default: true.
    include_other_bucket: true

    # Maximum stack depth (frames). 0 = unlimited. Default: 0.
    # Truncation removes root frames, keeping leaf frames (the hotspots).
    max_stack_depth: 0

    # Include profile/sample attributes as data point attributes. Default: false.
    # WARNING: this can significantly increase cardinality.
    include_profile_attributes: false

    # Suffix for unit annotations on KeyValueAndUnit attributes.
    # Only relevant when include_profile_attributes is true. Default: "#unit".
    unit_attribute_suffix: "#unit"
```

## Pipeline Configuration

The connector bridges a **profiles** pipeline to a **metrics** pipeline:

```yaml
receivers:
  otlp:
    protocols:
      grpc:

exporters:
  prometheusremotewrite:
    endpoint: http://prometheus:9090/api/v1/write

connectors:
  profilestometrics:
    top_n: 50
    max_stack_depth: 10

service:
  pipelines:
    profiles:
      receivers: [otlp]
      exporters: [profilestometrics]
    metrics:
      receivers: [profilestometrics]
      exporters: [prometheusremotewrite]
```

### Using Both Connectors Together

You can use `profilestologs` for full-fidelity archival and `profilestometrics` for
dashboards in the same collector:

```yaml
connectors:
  profilestologs:
  profilestometrics:
    top_n: 50

service:
  pipelines:
    profiles:
      receivers: [otlp]
      exporters: [profilestologs, profilestometrics]
    logs:
      receivers: [profilestologs]
      exporters: [otlp]
    metrics:
      receivers: [profilestometrics]
      exporters: [prometheusremotewrite]
```

## Stack Truncation

When `max_stack_depth` is set, stacks are truncated from the **root side**, keeping the
leaf frames that identify actual hotspots. A `...` prefix signals truncation:

```
# Original (4 frames):
main;http.Server.Serve;net/http.(*ServeMux).ServeHTTP;myapp.handleRequest

# max_stack_depth: 2 (keep 2 leaf frames):
...;net/http.(*ServeMux).ServeHTTP;myapp.handleRequest
```

Root truncation naturally merges stacks that differ only in their call chain ancestors,
reducing cardinality while preserving hotspot visibility.

## Top-N and the "(other)" Bucket

With `top_n: 2` and 5 stacks:

| Stack | Value | Emitted? |
|-------|-------|----------|
| `main;db.Query` | 90M | Yes (rank 1) |
| `main;json.Marshal` | 50M | Yes (rank 2) |
| `main;handler.Auth` | 10M | No -> (other) |
| `main;runtime.GC` | 5M | No -> (other) |
| `main;log.Write` | 3M | No -> (other) |

Output: 3 data points (2 named stacks + 1 `(other)` with value 18M).

The `(other)` bucket preserves total-value accuracy for rate calculations and
percentage views. Disable it with `include_other_bucket: false`.

## Known Limitations

- **Cardinality**: Even with top-N, high `top_n` values or `include_profile_attributes`
  can create high cardinality. Monitor your metrics backend.
- **Per-batch ranking**: Top-N is computed per `ConsumeProfiles` batch, not globally
  across time. The downstream metrics backend handles cross-batch aggregation.
- **Counter only**: This connector emits Sum (delta, monotonic) metrics. Gauge support
  (for in-use memory, goroutine counts) is not yet implemented.
- **No histogram**: Individual sample distribution is lost during aggregation. Use
  `profilestologs` if you need per-sample granularity.
