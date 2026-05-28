# Profiles to Logs Connector

| Status        |           |
| ------------- |-----------|
| Distributions | [] |
| Issues        | [![Open issues](https://img.shields.io/github/issues-search/open-telemetry/opentelemetry-collector-contrib?query=is%3Aissue%20is%3Aopen%20label%3Aconnector%2Fprofilestologs%20&label=open&color=orange&logo=opentelemetry)](https://github.com/open-telemetry/opentelemetry-collector-contrib/issues?q=is%3Aopen+is%3Aissue+label%3Aconnector%2Fprofilestologs) [![Closed issues](https://img.shields.io/github/issues-search/open-telemetry/opentelemetry-collector-contrib?query=is%3Aissue%20is%3Aclosed%20label%3Aconnector%2Fprofilestologs%20&label=closed&color=blue&logo=opentelemetry)](https://github.com/open-telemetry/opentelemetry-collector-contrib/issues?q=is%3Aclosed+is%3Aissue+label%3Aconnector%2Fprofilestologs) |

[alpha]: https://github.com/open-telemetry/opentelemetry-collector/blob/main/docs/component-stability.md#alpha

## Supported Pipeline Types

| [Exporter Pipeline Type] | [Receiver Pipeline Type] | [Stability Level] |
| ------------------------ | ------------------------ | ----------------- |
| profiles | logs | [alpha] |

[Exporter Pipeline Type]: https://github.com/open-telemetry/opentelemetry-collector/blob/main/connector/README.md#exporter-pipeline-type
[Receiver Pipeline Type]: https://github.com/open-telemetry/opentelemetry-collector/blob/main/connector/README.md#receiver-pipeline-type
[Stability Level]: https://github.com/open-telemetry/opentelemetry-collector/blob/main/docs/component-stability.md#stability-levels

## Overview

The `profilestologs` connector fully denormalizes OTel profiles data into individual log records.
This allows profile data to be forwarded to any backend that supports OTLP Logs, even if it has
no native profiling support. Flame-graph–style collapsed stack strings, sample values, trace
context, and all profile/sample attributes are preserved in the output log records.

Each profile `Sample` is converted into one or more `LogRecord`s:

- **Body**: a collapsed stack trace string, semicolon-separated, ordered root → leaf
  (async-profiler convention), e.g. `main;http.Server.Serve;myapp.handleRequest`
- **Attributes**: `profile.id`, sample values, sample type/unit, period, timing, and trace
  context from the sample's link table entry (see [Attributes](#attributes) below)
- **Resource** and **InstrumentationScope** are passed through unchanged from the input profiles

## Configuration

If you are not already familiar with connectors, you may find it helpful to first visit the
[Connectors README].

```yaml
connectors:
  profilestologs:
    # How samples fan-out into log records.
    # Options: one_per_timestamp (default), one_per_sample, one_per_sample_with_timestamps_array
    mapping_strategy: one_per_timestamp

    # Optional: cap on log records produced per input Profile. Unset = no cap.
    # max_records_per_profile: 100000

    # Include per-frame detail arrays in addition to the collapsed body string.
    # Default: false
    include_stack_frames_detail: false

    # Suffix appended to attribute keys for unit annotations on KeyValueAndUnit attributes.
    # Default: "#unit"
    unit_attribute_suffix: "#unit"
```

### `mapping_strategy`

Controls how a single `Sample` fans out into log records:

| Strategy | Behavior |
|----------|----------|
| `one_per_timestamp` *(default)* | Emits **N** records when `TimestampsUnixNano` is non-empty — one per timestamp. Per-record value = `Values[i]` if lengths match, `Values[0]` if one value is broadcast, or `1` if values are empty. When `TimestampsUnixNano` is empty, emits **1** record with `Profile.Time` and all values as an array. |
| `one_per_sample` | Emits exactly **1** record per `Sample`. All values and timestamps are stored as arrays (`profile.sample.value`, `profile.sample.timestamps`). |
| `one_per_sample_with_timestamps_array` | Alias for `one_per_sample`. |

### `max_records_per_profile`

Optional integer cap on the number of log records produced per input `Profile`. When the cap is
reached, remaining samples are silently dropped. Useful for protecting downstream pipelines from
very high-cardinality profiles.

### `include_stack_frames_detail`

When `true`, the following parallel arrays (root → leaf, same length) are added to each log
record in addition to the collapsed body string:

| Attribute | Type | Description |
|-----------|------|-------------|
| `profile.stack.frames` | string[] | Resolved frame labels (same content as body, split) |
| `profile.stack.functions` | string[] | Resolved function names |
| `profile.stack.system_names` | string[] | Mangled / system names |
| `profile.stack.filenames` | string[] | Source file names |
| `profile.stack.lines` | int64[] | Source line numbers |
| `profile.stack.columns` | int64[] | Source column numbers |
| `profile.stack.addresses` | string[] | Hex instruction addresses |
| `profile.stack.mappings` | string[] | Mapping (binary/library) filenames |

### `unit_attribute_suffix`

For every `KeyValueAndUnit` attribute that carries a non-empty unit string, the connector emits
a companion attribute `<key><suffix>` = `"<unit>"`. The default suffix is `#unit`, producing
keys like `cpu.time#unit`.

**Known limitation:** if an upstream profile already uses an attribute key ending in the
configured suffix, it will collide with a generated unit annotation. Change `unit_attribute_suffix`
to a different value to avoid this.

## Attributes

### Fixed attributes emitted on every log record

| Attribute | Type | Source | Condition |
|-----------|------|--------|-----------|
| `profile.id` | string (32-char hex) | `Profile.ProfileID` | Only when not all-zero |
| `profile.sample.value` | int64[] | Sample values (see strategy) | Always |
| `profile.sample.type` | string | `SampleType.type` | When non-empty |
| `profile.sample.unit` | string | `SampleType.unit` | When non-empty |
| `profile.sample.timestamps` | int64[] | `Sample.TimestampsUnixNano` | Only in `one_per_sample`, when non-empty |
| `profile.period` | int64 | `Profile.Period` | When non-zero |
| `profile.period.type` | string | `PeriodType.type` | When non-empty |
| `profile.period.unit` | string | `PeriodType.unit` | When non-empty |
| `profile.duration_ns` | int64 | `Profile.DurationNano` | When non-zero |
| `profile.start_time_unix_nano` | int64 | `Profile.Time` | When non-zero |

### Trace context

When a sample carries a non-zero `LinkIndex`, the referenced `Link` entry is used to populate:

- `LogRecord.TraceID` — when the link's TraceID is non-zero
- `LogRecord.SpanID` — when the link's SpanID is non-zero

### Profile- and sample-level attributes

All `KeyValueAndUnit` attribute entries referenced by `Profile.AttributeIndices` are applied
first, followed by those from `Sample.AttributeIndices`. When the same key appears in both,
the sample-level value wins.

## Timestamps

| Field | Source |
|-------|--------|
| `LogRecord.TimeUnixNano` | `TimestampsUnixNano[i]` (per-timestamp strategy) or `TimestampsUnixNano[0]` / `Profile.Time` (per-sample strategy) |
| `LogRecord.ObservedTimeUnixNano` | Always `Profile.Time` |

## Examples

### Minimal — profiles pipeline to log storage

```yaml
receivers:
  otlp:
    protocols:
      grpc:

exporters:
  otlp:
    endpoint: logs-backend:4317

connectors:
  profilestologs:

service:
  pipelines:
    profiles:
      receivers: [otlp]
      exporters: [profilestologs]
    logs:
      receivers: [profilestologs]
      exporters: [otlp]
```

### Profiles to Loki with stack frame detail

```yaml
receivers:
  otlp:
    protocols:
      grpc:

exporters:
  loki:
    endpoint: http://loki:3100/loki/api/v1/push

connectors:
  profilestologs:
    mapping_strategy: one_per_timestamp
    include_stack_frames_detail: true
    max_records_per_profile: 50000

service:
  pipelines:
    profiles:
      receivers: [otlp]
      exporters: [profilestologs]
    logs:
      receivers: [profilestologs]
      exporters: [loki]
```

### Example output log record

Given a CPU profile sample with stack `myapp.handleRequest` → `net/http.(*ServeMux).ServeHTTP`
→ `http.Server.Serve` → `main` and value `42000000 ns`:

```
TimeUnixNano:          <Profile.Time>
ObservedTimeUnixNano:  <Profile.Time>
SeverityNumber:        UNSPECIFIED
Body:                  "main;http.Server.Serve;net/http.(*ServeMux).ServeHTTP;myapp.handleRequest"
Attributes:
  profile.id                    = "a1b2c3d4e5f6..."
  profile.sample.value          = [42000000]
  profile.sample.type           = "cpu"
  profile.sample.unit           = "nanoseconds"
  profile.period                = 10000000
  profile.period.type           = "cpu"
  profile.period.unit           = "nanoseconds"
  profile.duration_ns           = 60000000000
  profile.start_time_unix_nano  = 1700000000000000000
Resource:  { service.name = "myservice" }
Scope:     { name = "async-profiler", version = "3.0" }
```

## Notes

- The profiles signal is currently **alpha** in the OpenTelemetry specification. Both the data
  model and this connector may change in future releases.
- `OriginalPayload` and `OriginalPayloadFormat` fields are always skipped.
- `SeverityNumber` is always left as `UNSPECIFIED`.
- `LogRecord.DroppedAttributesCount` is propagated from `Profile.DroppedAttributesCount`.
- This connector is not yet included in any standard distribution. To use it you must build a
  custom collector with the [OpenTelemetry Collector Builder (ocb)][ocb].

[Connectors README]: https://github.com/open-telemetry/opentelemetry-collector/blob/main/connector/README.md
[ocb]: https://opentelemetry.io/docs/collector/custom-collector/
