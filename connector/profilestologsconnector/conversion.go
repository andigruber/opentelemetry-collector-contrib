// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package profilestologsconnector // import "github.com/open-telemetry/opentelemetry-collector-contrib/connector/profilestologsconnector"

import (
	"encoding/hex"
	"strings"

	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pprofile"
)

// convertProfile converts a single Profile into log records appended to sl.
func convertProfile(sl plog.ScopeLogs, p pprofile.Profile, dict pprofile.ProfilesDictionary, cfg *Config) {
	records := sl.LogRecords()

	recordCount := 0
	capExceeded := false

	profileAttrIndices := p.AttributeIndices()

	for si := 0; si < p.Samples().Len(); si++ {
		sample := p.Samples().At(si)

		if cfg.MaxRecordsPerProfile > 0 {
			// Estimate records this sample will produce.
			strategy := cfg.MappingStrategy
			if strategy == MappingStrategyOnePerTimestamp && sample.TimestampsUnixNano().Len() > 0 {
				if recordCount+sample.TimestampsUnixNano().Len() > cfg.MaxRecordsPerProfile {
					capExceeded = true
					break
				}
			} else {
				if recordCount+1 > cfg.MaxRecordsPerProfile {
					capExceeded = true
					break
				}
			}
		}

		frames := resolveStack(sample.StackIndex(), dict)
		body := buildStackBody(frames)

		switch cfg.MappingStrategy {
		case MappingStrategyOnePerSample, MappingStrategyOnePerSampleWithTimestampsArray:
			lr := records.AppendEmpty()
			fillCommonLogRecord(lr, p, sample, dict, cfg, body, frames, profileAttrIndices)
			// Timestamp: first timestamp if present, else Profile.Time.
			if sample.TimestampsUnixNano().Len() > 0 {
				lr.SetTimestamp(pcommon.Timestamp(sample.TimestampsUnixNano().At(0)))
			} else {
				lr.SetTimestamp(p.Time())
			}
			// Store all values as array.
			valSlice := lr.Attributes().PutEmptySlice("profile.sample.value")
			for vi := 0; vi < sample.Values().Len(); vi++ {
				valSlice.AppendEmpty().SetInt(sample.Values().At(vi))
			}
			// Store all timestamps as array when non-empty.
			if sample.TimestampsUnixNano().Len() > 0 {
				tsSlice := lr.Attributes().PutEmptySlice("profile.sample.timestamps")
				for ti := 0; ti < sample.TimestampsUnixNano().Len(); ti++ {
					tsSlice.AppendEmpty().SetInt(int64(sample.TimestampsUnixNano().At(ti)))
				}
			}
			recordCount++

		default: // MappingStrategyOnePerTimestamp
			if sample.TimestampsUnixNano().Len() > 0 {
				n := sample.TimestampsUnixNano().Len()
				for i := 0; i < n; i++ {
					if cfg.MaxRecordsPerProfile > 0 && recordCount >= cfg.MaxRecordsPerProfile {
						capExceeded = true
						break
					}
					lr := records.AppendEmpty()
					fillCommonLogRecord(lr, p, sample, dict, cfg, body, frames, profileAttrIndices)
					lr.SetTimestamp(pcommon.Timestamp(sample.TimestampsUnixNano().At(i)))
					// Determine value for this record.
					var val int64 = 1
					switch {
					case sample.Values().Len() == n:
						val = sample.Values().At(i)
					case sample.Values().Len() == 1:
						val = sample.Values().At(0)
					}
					valSlice := lr.Attributes().PutEmptySlice("profile.sample.value")
					valSlice.AppendEmpty().SetInt(val)
					recordCount++
				}
			} else {
				// No timestamps: emit one record using Profile.Time and all values.
				lr := records.AppendEmpty()
				fillCommonLogRecord(lr, p, sample, dict, cfg, body, frames, profileAttrIndices)
				lr.SetTimestamp(p.Time())
				valSlice := lr.Attributes().PutEmptySlice("profile.sample.value")
				for vi := 0; vi < sample.Values().Len(); vi++ {
					valSlice.AppendEmpty().SetInt(sample.Values().At(vi))
				}
				recordCount++
			}
		}
	}

	_ = capExceeded // cap exceeded tracking could be used for metrics in Phase 4
}

// fillCommonLogRecord sets all fields on a LogRecord that are common across strategies,
// excluding the timestamp and value attributes (which are strategy-dependent).
func fillCommonLogRecord(
	lr plog.LogRecord,
	p pprofile.Profile,
	sample pprofile.Sample,
	dict pprofile.ProfilesDictionary,
	cfg *Config,
	body string,
	frames []frameDetail,
	profileAttrIndices pcommon.Int32Slice,
) {
	lr.SetObservedTimestamp(p.Time())
	lr.SetDroppedAttributesCount(p.DroppedAttributesCount())
	lr.Body().SetStr(body)

	attrs := lr.Attributes()

	// profile.id — only when non-zero.
	profileID := p.ProfileID()
	if !isZeroProfileID(profileID) {
		attrs.PutStr("profile.id", strings.ToLower(hex.EncodeToString(profileID[:])))
	}

	// Sample type / unit.
	sampleType := tableStr(dict, p.SampleType().TypeStrindex())
	if sampleType != "" {
		attrs.PutStr("profile.sample.type", sampleType)
	}
	sampleUnit := tableStr(dict, p.SampleType().UnitStrindex())
	if sampleUnit != "" {
		attrs.PutStr("profile.sample.unit", sampleUnit)
	}

	// Period info.
	if p.Period() != 0 {
		attrs.PutInt("profile.period", p.Period())
	}
	periodType := tableStr(dict, p.PeriodType().TypeStrindex())
	if periodType != "" {
		attrs.PutStr("profile.period.type", periodType)
	}
	periodUnit := tableStr(dict, p.PeriodType().UnitStrindex())
	if periodUnit != "" {
		attrs.PutStr("profile.period.unit", periodUnit)
	}

	// Duration and start time.
	if p.DurationNano() != 0 {
		attrs.PutInt("profile.duration_ns", int64(p.DurationNano()))
	}
	if p.Time() != 0 {
		attrs.PutInt("profile.start_time_unix_nano", int64(p.Time()))
	}

	// Trace context from LinkIndex.
	if sample.LinkIndex() != 0 && int(sample.LinkIndex()) < dict.LinkTable().Len() {
		link := dict.LinkTable().At(int(sample.LinkIndex()))
		traceID := link.TraceID()
		if traceID != pcommon.NewTraceIDEmpty() {
			lr.SetTraceID(traceID)
		}
		spanID := link.SpanID()
		if spanID != pcommon.NewSpanIDEmpty() {
			lr.SetSpanID(spanID)
		}
	}

	// Custom attributes (profile-level then sample-level; sample wins on collision).
	resolveAttributes(profileAttrIndices, sample.AttributeIndices(), dict, cfg, attrs)

	// Stack frame detail.
	if cfg.IncludeStackFramesDetail && len(frames) > 0 {
		setStackFrameDetailAttrs(attrs, frames)
	}
}

// isZeroProfileID reports whether the ProfileID is all-zero bytes.
func isZeroProfileID(id pprofile.ProfileID) bool {
	for _, b := range id {
		if b != 0 {
			return false
		}
	}
	return true
}
