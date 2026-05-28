# Planning Document: Profiles-to-Logs Connector

## Goal

Implement a **connector** (profiles → logs pipeline) that fully denormalizes the OTel profiles
data model into individual log records. This allows profile data to be ingested into any
backend that speaks OTLP Logs, even if it has no native profile support.

---

## Why a Connector, not a Processor or Exporter

| Option | Problem |
|--------|---------|
| Processor | Lives on a single pipeline type; cannot cross signals (profiles → logs) |
| Exporter | Terminal node — cannot feed a downstream logs pipeline/exporter |
| **Connector** | Bridges two pipelines: consumes `profiles` pipeline output, produces `logs` pipeline input ✓ |

A connector implements both a consumer interface (for profiles) and a producer interface (for
logs), which is exactly what crossing signal types requires. The collector core already
provides `xconnector.WithProfilesToLogs`.

---

## Component Identity

| Property | Value |
|----------|-------|
| Type | `profilestologs` |
| Class | `connector` |
| Stability | `alpha` (profiles signal is alpha) |
| Module path | `github.com/open-telemetry/opentelemetry-collector-contrib/connector/profilestologsconnector` |

---

## OTel Profiles Data Model — Verified Reference

Source: `opentelemetry-proto/.../profiles/v1development/profiles.proto`.

All data is **dictionary-encoded**. The `ProfilesDictionary` (shared per `Profiles` message)
holds these tables, each with `[0]` reserved as a zero-value sentinel meaning "unset / null":

| Table | Element | Notes |
|-------|---------|-------|
| `StringTable` | `string` | `[0]` is `""`; index `0` means "empty string / unset" |
| `AttributeTable` | `KeyValueAndUnit` | `[0]` is the zero `KeyValueAndUnit{}` |
| `MappingTable` | `Mapping` | `[0]` is the zero `Mapping{}` — used when mapping is unknown |
| `LocationTable` | `Location` | `[0]` is the zero `Location{}` |
| `FunctionTable` | `Function` | `[0]` is the zero `Function{}` |
| `LinkTable` | `Link` | `[0]` is the zero `Link{}` — used as "no trace link" sentinel |
| `StackTable` | `Stack` | `[0]` is the zero `Stack{}` |

### Critical Ordering Facts (from the proto comments)

- **`Stack.location_indices[0]` is the LEAF frame.** Iteration index 0 → leaf (innermost,
  most-recently-executing); last index → root.
- **`Location.lines[0]` is the INNERMOST inlined function** (the callee); `lines[last]` is
  the OUTERMOST (the function that did the inlining, i.e. the caller).
- These two are consistent: walking from leaf to root, you walk locations 0→N, and within
  each location you walk lines 0→N.

### Sample Shapes (from the proto comments)

A `Sample` MUST have at least one entry in `values` or `timestamps_unix_nano`. Three valid
shapes:

| Shape | `values` | `timestamps_unix_nano` | Meaning |
|-------|----------|------------------------|---------|
| A | `[]` | `[t1, t2, …, tN]` | N observations at the listed times, each with implicit value = 1 |
| B | `[V]` | `[]` | One aggregated observation of total value V (no timestamp detail) |
| C | `[v1, v2, …, vN]` | `[t1, t2, …, tN]` | N observations, each at `t_i` with value `v_i` |

All values share the **single** `Profile.SampleType` (one type+unit per profile, not an
array).

### Hierarchy

```
Profiles
  Dictionary                    ← shared lookup tables
  ResourceProfiles[]
    Resource                    ← resource attributes (service.name, host.name, …)
    SchemaUrl
    ScopeProfiles[]
      Scope                     ← instrumentation scope
      SchemaUrl
      Profiles[]
        ProfileID               ← 16-byte unique ID (all-zero = unset)
        SampleType              ← single ValueType (type_strindex, unit_strindex)
        PeriodType / Period     ← sampling interval type and value
        Time / DurationNano     ← collection window
        DroppedAttributesCount
        OriginalPayloadFormat   ← skipped
        OriginalPayload         ← skipped
        AttributeIndices        ← profile-level attributes
        Samples[]
          StackIndex            ← → StackTable[i].LocationIndices (0=leaf)
          AttributeIndices      ← sample-level attributes
          LinkIndex             ← → LinkTable[i] (0 = "no link" sentinel)
          Values[]              ← int64; len 0, 1, or matching timestamps len
          TimestampsUnixNano[]  ← per-observation timestamps
```

---

## Decisions Record

| # | Question | Decision |
|---|----------|----------|
| Q1 | `Sample.Values` representation | `profile.sample.value` (int64 array) + scalar fields for type/unit (since `SampleType` is singular) |
| Q2 | Unit annotation format | Parallel `<key>#unit` attribute (suffix configurable) |
| Q3 | Attribute precedence on collision | Sample-level wins over profile-level |
| Q4 | Collapsed stack ordering | Root-first in body string (reversed from `LocationIndices`) |
| Q5 | Inlined frames | All inlined frames emitted; within a location walk `lines[0]→lines[last]` = leaf→root |
| Q6 | Empty/missing stack | Emit log record with empty string body |
| Q7 | `OriginalPayload` / `OriginalPayloadFormat` | Both always skipped |
| Q8 | Severity | Left as `UNSPECIFIED (0)` |
| Q9 | `DroppedAttributesCount` | Mapped to `LogRecord.DroppedAttributesCount` |
| Q10 | Multiple `TimestampsUnixNano` | Configurable strategy; default = one log record per timestamp |
| G1 | `LinkIndex` "unset" detection | `LinkIndex == 0` means no link (sentinel) |
| G3 | Complex attribute values | `pcommon.Value.CopyTo()` preserves original type |
| G4 | Zero `ProfileID` | Omit `profile.id` attribute when ID is all-zero |
| G10 | Mapping strategy | Configurable + optional `max_records_per_profile` cap |
| G12 | Function name fallback | `function.name` → `function.system_name` → `mapping.filename@0xaddr` → `0xaddr` |

---

## Mapping: Profile → Log Records

### LogRecord Fan-out (`mapping_strategy` config)

The user controls how a `Sample` explodes into log records:

| Strategy | Behavior |
|----------|----------|
| `one_per_timestamp` *(default)* | If `TimestampsUnixNano` is non-empty: emit **N** records, one per timestamp. Per-record value = `Values[i]` if `len(Values)==N`, else `Values[0]` if `len(Values)==1`, else `1` if `Values` is empty. If `TimestampsUnixNano` is empty: emit **1** record with `Profile.Time` and all `Values` as array. |
| `one_per_sample` | Emit exactly **1** record per `Sample`. All values stored as array `profile.sample.value`. All timestamps stored as array `profile.sample.timestamps`. Record's `TimeUnixNano` = `TimestampsUnixNano[0]` if present, else `Profile.Time`. |
| `one_per_sample_with_timestamps_array` | Alias for `one_per_sample`. Explicit for clarity. |

Optional `max_records_per_profile: int` (default unset / no cap). If exceeded, remaining
samples are dropped and the count is added to a connector self-metric (Phase 4).

### Timestamp

| Strategy | Source for `LogRecord.TimeUnixNano` |
|----------|--------------------------------------|
| `one_per_timestamp` | `TimestampsUnixNano[i]` for the i-th record; `Profile.Time` if no timestamps |
| `one_per_sample` | `TimestampsUnixNano[0]` if present, else `Profile.Time` |

`LogRecord.ObservedTimeUnixNano` is **always** set to `Profile.Time`.

### Body

The log body is the **collapsed stack trace string** — semicolon-separated frame labels,
ordered **root → leaf** (async-profiler convention), e.g.:

```
main;http.Server.Serve;net/http.(*ServeMux).ServeHTTP;myapp.handleRequest
```

Construction algorithm:

1. Read `StackTable[Sample.StackIndex].LocationIndices`. If empty or `StackIndex == 0`
   (sentinel), body is `""`.
2. Walk `LocationIndices` from **last to first** (root → leaf).
3. For each `Location`, walk its `Lines` from **last to first** (outermost → innermost,
   i.e. caller → callee).
4. For each `Line`, resolve its frame label via `FunctionTable[Line.FunctionIndex]`:
   - If `function.name_strindex != 0` → use `StringTable[name_strindex]`
   - Else if `function.system_name_strindex != 0` → use `StringTable[system_name_strindex]`
   - Else if `Location.mapping_index != 0` →
     `StringTable[Mapping.filename_strindex] + "@0x" + hex(Location.address)`
   - Else → `"0x" + hex(Location.address)`
5. Join with `;`.

If a `Location` has no `Lines` (rare, but possible), emit one frame using the
mapping/address fallback directly.

### Resource → LogRecord Resource

Pass through the `Resource` (and `SchemaUrl`) unchanged.

### Scope → LogRecord InstrumentationScope

Pass through `InstrumentationScope` (and `SchemaUrl`) unchanged.

### Fixed Log Attributes

`pcommon.Value` has no unsigned integer type; uint64 proto fields are stored as int64 via
`PutInt` / `SetInt` — the same convention used throughout the collector.

| Attribute key | Type | Source | When emitted |
|---------------|------|--------|--------------|
| `profile.id` | string (32-hex) | hex of `Profile.ProfileID` | Only when not all-zero |
| `profile.sample.value` | int64[] | see strategy table | Always |
| `profile.sample.type` | string | `StringTable[SampleType.TypeStrindex]` | When non-empty |
| `profile.sample.unit` | string | `StringTable[SampleType.UnitStrindex]` | When non-empty |
| `profile.sample.timestamps` | int64[] | `Sample.TimestampsUnixNano` cast to int64 | Only in `one_per_sample` strategy, when non-empty |
| `profile.period` | int64 | `Profile.Period` | When non-zero |
| `profile.period.type` | string | `StringTable[PeriodType.TypeStrindex]` | When non-empty |
| `profile.period.unit` | string | `StringTable[PeriodType.UnitStrindex]` | When non-empty |
| `profile.duration_ns` | int64 | `Profile.DurationNano` cast to int64 | When non-zero |
| `profile.start_time_unix_nano` | int64 | `Profile.Time` cast to int64 | When non-zero |

### Trace Context

If `Sample.LinkIndex != 0`:

| Source | Log field |
|--------|-----------|
| `LinkTable[LinkIndex].TraceID` | `LogRecord.TraceID` (only if non-zero) |
| `LinkTable[LinkIndex].SpanID` | `LogRecord.SpanID` (only if non-zero) |

### `KeyValueAndUnit` Attributes

`Profile.AttributeIndices` are applied first, then `Sample.AttributeIndices` (sample wins
on key collision).

For each `KeyValueAndUnit` entry:
- `key = StringTable[KeyValueAndUnit.KeyStrindex]`
- `value` = `KeyValueAndUnit.Value` copied via `pcommon.Value.CopyTo()` (preserves
  string/int/double/bool/map/array types as-is)
- If `KeyValueAndUnit.UnitStrindex != 0`: also emit `<key><unit_suffix>` as a string
  attribute with the resolved unit (default suffix: `#unit`, configurable).

**Known limitation:** if an upstream profile legitimately uses an attribute key that ends in
the configured `unit_attribute_suffix`, the upstream key may collide with a generated unit
annotation. Documented in the README; users can change the suffix.

### Dropped Attributes

`LogRecord.DroppedAttributesCount = Profile.DroppedAttributesCount`. If
`max_records_per_profile` is hit, the count of dropped samples is tracked via a connector
self-metric (Phase 4) — it is NOT added to `DroppedAttributesCount`, since these are
dropped records, not dropped attributes.

### Stack Trace Detail Attributes (when `include_stack_frames_detail: true`)

| Attribute key | Type | Value | When empty stack |
|---------------|------|-------|-------------------|
| `profile.stack.frames` | string[] | frame labels (root → leaf) | omitted |
| `profile.stack.functions` | string[] | resolved function names | omitted |
| `profile.stack.system_names` | string[] | resolved system/mangled names | omitted |
| `profile.stack.filenames` | string[] | resolved source file names | omitted |
| `profile.stack.lines` | int64[] | line numbers | omitted |
| `profile.stack.columns` | int64[] | column numbers | omitted |
| `profile.stack.addresses` | string[] | hex addresses | omitted |
| `profile.stack.mappings` | string[] | mapping filenames | omitted |

All arrays have the same length and are root→leaf ordered, mirroring the body string.

---

## Output Grouping

One input `pprofile.Profiles` produces **one** output `plog.Logs`:

- For each `ResourceProfiles` in input → one `ResourceLogs` in output (Resource + SchemaUrl preserved).
- For each `ScopeProfiles` in input → one `ScopeLogs` in output (Scope + SchemaUrl preserved).
- All log records derived from `Profile`s in that scope go into that `ScopeLogs.LogRecords`.

---

## Configuration Schema

```yaml
connectors:
  profilestologs:
    # How samples explode to log records:
    #   one_per_timestamp (default), one_per_sample, one_per_sample_with_timestamps_array
    mapping_strategy: one_per_timestamp

    # Optional cap on log records produced per input Profile. Unset = no cap.
    # max_records_per_profile: 100000

    # Include per-frame detail attributes in addition to the collapsed body string.
    # Default: false.
    include_stack_frames_detail: false

    # Attribute key suffix for unit annotations on KeyValueAndUnit attributes.
    # Default: "#unit"
    unit_attribute_suffix: "#unit"
```

---

## File / Directory Layout

```
connector/profilestologsconnector/
  doc.go
  config.go                    ← Config struct + Validate()
  factory.go                   ← NewFactory()
  connector.go                 ← Connector impl + ConsumeProfiles()
  conversion.go                ← Core: profile → []LogRecord
  stack.go                     ← Stack/frame resolution helpers
  attributes.go                ← Attribute table resolution helpers
  config_test.go
  conversion_test.go
  connector_test.go
  metadata.yaml
  generated_component_test.go
  generated_package_test.go
  internal/metadata/
  go.mod / go.sum
  Makefile
  README.md                    ← Phase 4
  docs/
    plan.md                    ← this file
```

### `metadata.yaml`

```yaml
type: profilestologs

status:
  class: connector
  stability:
    alpha: [profiles_to_logs]
  distributions: []
  codeowners:
    active: []

tests:
  config:
```

---

## Key Dependencies

| Module | Usage |
|--------|-------|
| `go.opentelemetry.io/collector/pdata/pprofile` | Input data model |
| `go.opentelemetry.io/collector/pdata/plog` | Output data model |
| `go.opentelemetry.io/collector/pdata/pcommon` | Value/attribute primitives |
| `go.opentelemetry.io/collector/consumer` | `consumer.Logs` |
| `go.opentelemetry.io/collector/connector` | `connector.Factory`, `connector.Settings` |
| `go.opentelemetry.io/collector/connector/xconnector` | `xconnector.WithProfilesToLogs` |
| `go.opentelemetry.io/collector/component` | `component.Config`, lifecycle |

---

## Implementation Phases

### Phase 1 — Scaffold ✅
- [x] Create `connector/profilestologsconnector/` directory and Go module
- [x] Write `metadata.yaml` and generate metadata package
- [x] `factory.go` with `NewFactory()` using `xconnector.WithProfilesToLogs`
- [x] Register module in `versions.yaml`

### Phase 2 — Core Conversion ✅
- [x] `attributes.go`: resolve `[]int32 AttributeIndices` → `pcommon.Map` using
      `AttributeTable` + `StringTable`, with unit-suffix expansion
- [x] `stack.go`: resolve `StackIndex` → `[]frameDetail` root→leaf, with inlined frames and
      the function-name fallback chain
- [x] `conversion.go`: `convertProfile()` iterating samples per the chosen `mapping_strategy`
- [x] `connector.go`: `ConsumeProfiles()` iterating
      ResourceProfiles → ScopeProfiles → Profiles, building one `plog.Logs`, forwarding to
      the downstream `consumer.Logs`

### Phase 3 — Tests ✅
- [x] Stack resolution: empty stack; single frame; deep stack; inlined frames; missing
      function name (fallback to system name); missing both (fallback to mapping@addr);
      no mapping (bare hex addr); location with no lines
- [x] Attribute resolution: scalar values; unit annotations; profile-vs-sample collision
      (sample wins); custom unit suffix
- [x] Trace context: `LinkIndex == 0` produces no trace context; non-zero link with
      zero TraceID/SpanID produces no trace context; non-zero link sets TraceID/SpanID
- [x] Sample shapes: empty values + N timestamps (implicit value=1); one value + zero
      timestamps; N values + N timestamps; one value + N timestamps (broadcast)
- [x] All three `mapping_strategy` modes
- [x] `max_records_per_profile` cap behavior
- [x] `include_stack_frames_detail` true/false
- [x] Custom `unit_attribute_suffix`
- [x] Full integration test: realistic `Profiles` → expected `plog.Logs`

### Phase 4 — Polish (TODO)
- [ ] `README.md` with config reference, examples, and known limitations
- [ ] Benchmark conversion at 10k / 100k samples per profile
- [ ] Self-metrics for dropped-records-due-to-cap

---

## Example Output

**Input** profile sample:
- Stack (leaf→root in storage): `myapp.handleRequest` → `net/http.(*ServeMux).ServeHTTP` → `http.Server.Serve` → `main`
- `Sample.Values = [42000000]`
- `Profile.SampleType = {type:"cpu", unit:"nanoseconds"}`
- No timestamps, `mapping_strategy: one_per_timestamp`

**Output** log record (1 record, since no per-sample timestamps):
```
TimeUnixNano:          <Profile.Time>
ObservedTimeUnixNano:  <Profile.Time>
SeverityNumber:        UNSPECIFIED
Body:                  "main;http.Server.Serve;net/http.(*ServeMux).ServeHTTP;myapp.handleRequest"
Attributes:
  profile.id                   = "a1b2c3d4..."
  profile.sample.value         = [42000000]
  profile.sample.type          = "cpu"
  profile.sample.unit          = "nanoseconds"
  profile.period               = 10000000
  profile.period.type          = "cpu"
  profile.period.unit          = "nanoseconds"
  profile.duration_ns          = 60000000000
  profile.start_time_unix_nano = 1700000000000000000
Resource:  { service.name="myservice", ... }
Scope:     { name="async-profiler", version="3.0" }
```
