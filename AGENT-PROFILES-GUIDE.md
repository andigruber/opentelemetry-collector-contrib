# Agent Guide: Profiles Connectors — Binaries & Configuration

## Quick orientation

This repo is `opentelemetry-collector-contrib`. Two profile connectors and a ready-to-use
custom collector binary live here. Everything below is relative to the **repo root**.

- **`profilestologs`** — lossless conversion of every profile sample into individual log records
- **`profilestometrics`** — aggregates profile samples into counter metrics with top-N stack filtering

The binary is deployed to the `opentelemetry-demo-webstore` EC2 instance where it runs alongside
the `otelcol-ebpf-profiler` to convert eBPF profiles into OTLP logs/metrics and forward them to Bindplane.
See `AGENTS.md` in that repo for the full deployment context.

---

## 1. Pre-built binaries

| Binary | Platform | Path |
|--------|----------|------|
| `otelcol-profiles` | Linux amd64 (ELF) | `dist/otelcol-profiles/otelcol-profiles` |
| `otelcol-profiles.exe` | Windows amd64 | `dist/otelcol-profiles/otelcol-profiles.exe` |

Copy the appropriate binary to your target host and make it executable:

```bash
chmod +x otelcol-profiles
./otelcol-profiles --config=collector-config.yaml
```

Verify the connector is registered:

```bash
./otelcol-profiles components
# Look for:  - name: profilestologs
#             - name: profilestometrics
```

---

## 2. Rebuilding the binary

The OCB builder manifest is at the repo root:

```
otelcol-profiles-builder.yaml
```

Install OCB (one-time):

```bash
go install go.opentelemetry.io/collector/cmd/builder@v0.152.0
```

Build for Linux (from repo root):

```powershell
$env:GOOS="linux"; $env:GOARCH="amd64"; builder --config=otelcol-profiles-builder.yaml
```

Build for other targets by changing `GOOS`/`GOARCH`:

| Target | GOOS | GOARCH |
|--------|------|--------|
| Linux amd64 | `linux` | `amd64` |
| Linux arm64 | `linux` | `arm64` |
| macOS arm64 | `darwin` | `arm64` |
| Windows amd64 | `windows` | `amd64` |

Output lands in `dist/otelcol-profiles/`.

### Deploying the new binary to EC2 (after rebuilding)

After a successful build, copy the Linux binary to EC2 and install it:

```powershell
# From Windows (PowerShell) — uses WSL for rsync
wsl bash -c "
  cp /mnt/c/Users/<user>/.ssh/GDN-key.pem /tmp/GDN-key.pem
  chmod 600 /tmp/GDN-key.pem
  rsync -avz -e 'ssh -i /tmp/GDN-key.pem' \
    /mnt/<drive>/Workspaces/git/opentelemetry-collector-contrib/dist/otelcol-profiles/otelcol-profiles \
    ec2-user@10.176.68.40:/tmp/otelcol-profiles
"

# Install on EC2
ssh -i ~/.ssh/GDN-key.pem ec2-user@10.176.68.40 `
  "sudo cp /tmp/otelcol-profiles /opt/ebpf-profiler/otelcol-profiles && sudo chmod +x /opt/ebpf-profiler/otelcol-profiles && /opt/ebpf-profiler/otelcol-profiles components | grep profilestologs"
```

Then restart the converter (see `AGENTS.md` in the demo-webstore repo for the full start commands).

---

## 3. Connector source & documentation

### profilestologs (profiles -> logs)

| What | Path |
|------|------|
| Connector source | `connector/profilestologsconnector/` |
| README (config reference) | `connector/profilestologsconnector/README.md` |
| Detailed design notes | `connector/profilestologsconnector/docs/plan.md` |
| Config struct | `connector/profilestologsconnector/config.go` |

### profilestometrics (profiles -> metrics)

| What | Path |
|------|------|
| Connector source | `connector/profilestometricsconnector/` |
| README (config reference) | `connector/profilestometricsconnector/README.md` |
| Detailed design notes | `connector/profilestologsconnector/docs/profiles-to-metrics-plan.md` |
| Config struct | `connector/profilestometricsconnector/config.go` |

---

## 4. Collector config — profilestologs

The connector bridges a **profiles** pipeline (exporter side) to a **logs** pipeline (receiver side).

### Minimal config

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

### Full config with all options

```yaml
connectors:
  profilestologs:
    # How each Sample fans out into log records.
    # one_per_timestamp (default) | one_per_sample | one_per_sample_with_timestamps_array
    mapping_strategy: one_per_timestamp

    # Cap log records per input Profile. Unset = no cap.
    # max_records_per_profile: 100000

    # Add per-frame detail arrays alongside the collapsed body string.
    include_stack_frames_detail: false

    # Suffix for unit annotations on KeyValueAndUnit attributes.
    unit_attribute_suffix: "#unit"
```

### Live config (demo-webstore deployment)

The deployed config is at `src/otel-collector/otelcol-profiles-config.yml` in the
`opentelemetry-demo-webstore` repo. It receives profiles from `otelcol-ebpf-profiler`
on `localhost:4320` and ships logs to Bindplane at `172.18.0.1:4317`.

### What each log record contains

- **Body**: collapsed stack string, root → leaf, e.g.
  `main;http.Server.Serve;net/http.(*ServeMux).ServeHTTP;myapp.handleRequest`
- **Attributes**: `profile.id`, `profile.sample.value`, `profile.sample.type`,
  `profile.sample.unit`, `profile.period`, `profile.duration_ns`,
  `profile.start_time_unix_nano`, plus all profile- and sample-level attributes
- **Trace context**: `TraceID` / `SpanID` populated from the sample's link entry when present
- **Resource** and **InstrumentationScope**: passed through unchanged

---

## 5. Collector config — profilestometrics

The connector bridges a **profiles** pipeline (exporter side) to a **metrics** pipeline (receiver side).
It aggregates profile samples into counter metrics, emitting only the top-N hottest stacks per batch.

### Minimal config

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

service:
  pipelines:
    profiles:
      receivers: [otlp]
      exporters: [profilestometrics]
    metrics:
      receivers: [profilestometrics]
      exporters: [prometheusremotewrite]
```

### Full config with all options

```yaml
connectors:
  profilestometrics:
    # Number of top stacks to emit per sample type. Default: 100.
    top_n: 100

    # Emit "(other)" bucket summing stacks outside top N. Default: true.
    include_other_bucket: true

    # Max stack depth (frames). 0 = unlimited. Truncates root frames.
    max_stack_depth: 0

    # Include profile/sample attributes on data points. Default: false.
    # WARNING: increases cardinality.
    include_profile_attributes: false

    # Unit annotation suffix. Default: "#unit".
    unit_attribute_suffix: "#unit"
```

### What each metric data point contains

- **Metric name**: `profile.<type>.<unit>` (e.g. `profile.cpu.nanoseconds`)
- **Type**: Sum (delta, monotonic)
- **Attributes**: `profile.stack` (collapsed stack string), `profile.leaf_function` (hotspot function)
- **Value**: aggregated total sample value for that stack

### Using both connectors together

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

---

## 6. Key facts for troubleshooting

- Component type strings: `profilestologs` and `profilestometrics` (used in collector config and `components` output)
- Stability: **alpha** — the profiles signal is still experimental
- Go modules:
  - `github.com/open-telemetry/opentelemetry-collector-contrib/connector/profilestologsconnector`
  - `github.com/open-telemetry/opentelemetry-collector-contrib/connector/profilestometricsconnector`
- Collector version: **v0.152.0**
- The connector is **not** in any official distribution; this custom binary is the only way to use it
- The `otelcol-profiles` binary includes **only**: `otlp` receiver, `batch`/`memory_limiter` processors, `otlp_grpc`/`otlp_http`/`debug` exporters, `profilestologs` and `profilestometrics` connectors. It does **not** include the `profiling` receiver or `transform` processor — those live in `otelcol-ebpf-profiler`.
- Converter metrics port: `18889` (avoids conflict with main collector on `8888` and eBPF profiler on `18888`)
- Converter log: `/data/profiles/converter.log` on EC2
