// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package profilestologsconnector

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pprofile"
)

// makeProfile builds a minimal Profile for testing. It returns the profile and its dictionary.
func makeProfile() (pprofile.Profile, pprofile.ProfilesDictionary) {
	profiles := pprofile.NewProfiles()
	rp := profiles.ResourceProfiles().AppendEmpty()
	sp := rp.ScopeProfiles().AppendEmpty()
	p := sp.Profiles().AppendEmpty()
	return p, profiles.Dictionary()
}

// getScopeLogs creates an empty ScopeLogs to receive log records.
func newScopeLogs() plog.ScopeLogs {
	return plog.NewLogs().ResourceLogs().AppendEmpty().ScopeLogs().AppendEmpty()
}

// TestConvertProfile_NoTimestamps_OnePerTimestamp verifies that when a sample has no timestamps,
// one log record is emitted with Profile.Time as the timestamp.
func TestConvertProfile_NoTimestamps_OnePerTimestamp(t *testing.T) {
	p, dict := makeProfile()
	p.SetTime(pcommon.Timestamp(1000))
	sample := p.Samples().AppendEmpty()
	sample.Values().Append(42)

	sl := newScopeLogs()
	cfg := defaultCfg()
	convertProfile(sl, p, dict, cfg)

	require.Equal(t, 1, sl.LogRecords().Len())
	lr := sl.LogRecords().At(0)
	assert.Equal(t, pcommon.Timestamp(1000), lr.Timestamp())
	assert.Equal(t, pcommon.Timestamp(1000), lr.ObservedTimestamp())
	vals, ok := lr.Attributes().Get("profile.sample.value")
	require.True(t, ok)
	require.Equal(t, 1, vals.Slice().Len())
	assert.Equal(t, int64(42), vals.Slice().At(0).Int())
}

// TestConvertProfile_WithTimestamps_OnePerTimestamp verifies one log record per timestamp.
func TestConvertProfile_WithTimestamps_OnePerTimestamp(t *testing.T) {
	p, dict := makeProfile()
	p.SetTime(pcommon.Timestamp(1000))
	sample := p.Samples().AppendEmpty()
	sample.Values().Append(10)
	sample.Values().Append(20)
	sample.TimestampsUnixNano().Append(100)
	sample.TimestampsUnixNano().Append(200)

	sl := newScopeLogs()
	convertProfile(sl, p, dict, defaultCfg())

	require.Equal(t, 2, sl.LogRecords().Len())
	lr0 := sl.LogRecords().At(0)
	lr1 := sl.LogRecords().At(1)
	assert.Equal(t, pcommon.Timestamp(100), lr0.Timestamp())
	assert.Equal(t, pcommon.Timestamp(200), lr1.Timestamp())

	getVal := func(lr plog.LogRecord) int64 {
		v, _ := lr.Attributes().Get("profile.sample.value")
		return v.Slice().At(0).Int()
	}
	assert.Equal(t, int64(10), getVal(lr0))
	assert.Equal(t, int64(20), getVal(lr1))
}

// TestConvertProfile_WithTimestamps_ScalarValue verifies that when len(Values)==1 != len(timestamps),
// the single value is used for all timestamp records.
func TestConvertProfile_WithTimestamps_ScalarValue(t *testing.T) {
	p, dict := makeProfile()
	sample := p.Samples().AppendEmpty()
	sample.Values().Append(99)
	sample.TimestampsUnixNano().Append(111)
	sample.TimestampsUnixNano().Append(222)
	sample.TimestampsUnixNano().Append(333)

	sl := newScopeLogs()
	convertProfile(sl, p, dict, defaultCfg())

	require.Equal(t, 3, sl.LogRecords().Len())
	for i := 0; i < 3; i++ {
		lr := sl.LogRecords().At(i)
		v, ok := lr.Attributes().Get("profile.sample.value")
		require.True(t, ok)
		assert.Equal(t, int64(99), v.Slice().At(0).Int())
	}
}

// TestConvertProfile_EmptyValues_WithTimestamps verifies value=1 when Values is empty.
func TestConvertProfile_EmptyValues_WithTimestamps(t *testing.T) {
	p, dict := makeProfile()
	sample := p.Samples().AppendEmpty()
	// No values, 2 timestamps.
	sample.TimestampsUnixNano().Append(10)
	sample.TimestampsUnixNano().Append(20)

	sl := newScopeLogs()
	convertProfile(sl, p, dict, defaultCfg())

	require.Equal(t, 2, sl.LogRecords().Len())
	v, ok := sl.LogRecords().At(0).Attributes().Get("profile.sample.value")
	require.True(t, ok)
	assert.Equal(t, int64(1), v.Slice().At(0).Int())
}

// TestConvertProfile_OnePerSample verifies that one_per_sample emits one record per sample.
func TestConvertProfile_OnePerSample(t *testing.T) {
	p, dict := makeProfile()
	p.SetTime(pcommon.Timestamp(500))
	// Sample with timestamps.
	s := p.Samples().AppendEmpty()
	s.Values().Append(7)
	s.Values().Append(8)
	s.TimestampsUnixNano().Append(100)
	s.TimestampsUnixNano().Append(200)

	cfg := defaultCfg()
	cfg.MappingStrategy = MappingStrategyOnePerSample

	sl := newScopeLogs()
	convertProfile(sl, p, dict, cfg)

	require.Equal(t, 1, sl.LogRecords().Len())
	lr := sl.LogRecords().At(0)
	// Timestamp should be first timestamp.
	assert.Equal(t, pcommon.Timestamp(100), lr.Timestamp())
	// All values as array.
	vals, ok := lr.Attributes().Get("profile.sample.value")
	require.True(t, ok)
	assert.Equal(t, 2, vals.Slice().Len())
	// Timestamps array present.
	ts, ok := lr.Attributes().Get("profile.sample.timestamps")
	require.True(t, ok)
	assert.Equal(t, 2, ts.Slice().Len())
}

// TestConvertProfile_OnePerSample_NoTimestamps uses Profile.Time as fallback.
func TestConvertProfile_OnePerSample_NoTimestamps(t *testing.T) {
	p, dict := makeProfile()
	p.SetTime(pcommon.Timestamp(999))
	s := p.Samples().AppendEmpty()
	s.Values().Append(3)

	cfg := defaultCfg()
	cfg.MappingStrategy = MappingStrategyOnePerSample

	sl := newScopeLogs()
	convertProfile(sl, p, dict, cfg)

	require.Equal(t, 1, sl.LogRecords().Len())
	lr := sl.LogRecords().At(0)
	assert.Equal(t, pcommon.Timestamp(999), lr.Timestamp())
	// No timestamps attribute.
	_, hasTSAttr := lr.Attributes().Get("profile.sample.timestamps")
	assert.False(t, hasTSAttr)
}

// TestConvertProfile_MaxRecordsPerProfile caps output records.
func TestConvertProfile_MaxRecordsPerProfile(t *testing.T) {
	p, dict := makeProfile()
	// Add 5 samples with 2 timestamps each → would produce 10 records without cap.
	for i := 0; i < 5; i++ {
		s := p.Samples().AppendEmpty()
		s.TimestampsUnixNano().Append(uint64(i*2 + 1))
		s.TimestampsUnixNano().Append(uint64(i*2 + 2))
	}

	cfg := defaultCfg()
	cfg.MaxRecordsPerProfile = 3

	sl := newScopeLogs()
	convertProfile(sl, p, dict, cfg)

	assert.LessOrEqual(t, sl.LogRecords().Len(), 3)
}

// TestConvertProfile_TraceContext_NoLink verifies no TraceID/SpanID set when LinkIndex==0.
func TestConvertProfile_TraceContext_NoLink(t *testing.T) {
	p, dict := makeProfile()
	s := p.Samples().AppendEmpty()
	s.SetLinkIndex(0) // sentinel

	sl := newScopeLogs()
	convertProfile(sl, p, dict, defaultCfg())

	require.Equal(t, 1, sl.LogRecords().Len())
	lr := sl.LogRecords().At(0)
	assert.Equal(t, pcommon.NewTraceIDEmpty(), lr.TraceID())
	assert.Equal(t, pcommon.NewSpanIDEmpty(), lr.SpanID())
}

// TestConvertProfile_TraceContext_WithLink verifies TraceID/SpanID are set from LinkTable.
func TestConvertProfile_TraceContext_WithLink(t *testing.T) {
	p, dict := makeProfile()

	// Add sentinel link at index 0.
	ensureSentinels(dict)
	link := dict.LinkTable().AppendEmpty()
	wantTraceID := pcommon.TraceID([16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16})
	wantSpanID := pcommon.SpanID([8]byte{1, 2, 3, 4, 5, 6, 7, 8})
	link.SetTraceID(wantTraceID)
	link.SetSpanID(wantSpanID)
	linkIdx := int32(dict.LinkTable().Len() - 1)

	s := p.Samples().AppendEmpty()
	s.SetLinkIndex(linkIdx)

	sl := newScopeLogs()
	convertProfile(sl, p, dict, defaultCfg())

	require.Equal(t, 1, sl.LogRecords().Len())
	lr := sl.LogRecords().At(0)
	assert.Equal(t, wantTraceID, lr.TraceID())
	assert.Equal(t, wantSpanID, lr.SpanID())
}

// TestConvertProfile_TraceContext_ZeroTraceID verifies zero TraceID is not set.
func TestConvertProfile_TraceContext_ZeroTraceID(t *testing.T) {
	p, dict := makeProfile()

	ensureSentinels(dict)
	link := dict.LinkTable().AppendEmpty()
	// TraceID is zero, SpanID is zero.
	link.SetTraceID(pcommon.NewTraceIDEmpty())
	link.SetSpanID(pcommon.NewSpanIDEmpty())
	linkIdx := int32(dict.LinkTable().Len() - 1)

	s := p.Samples().AppendEmpty()
	s.SetLinkIndex(linkIdx)

	sl := newScopeLogs()
	convertProfile(sl, p, dict, defaultCfg())

	lr := sl.LogRecords().At(0)
	assert.Equal(t, pcommon.NewTraceIDEmpty(), lr.TraceID())
	assert.Equal(t, pcommon.NewSpanIDEmpty(), lr.SpanID())
}

// TestConvertProfile_ProfileID_NonZero verifies profile.id is set when non-zero.
func TestConvertProfile_ProfileID_NonZero(t *testing.T) {
	p, dict := makeProfile()
	var id pprofile.ProfileID
	id[0] = 0xab
	id[1] = 0xcd
	p.SetProfileID(id)
	p.Samples().AppendEmpty()

	sl := newScopeLogs()
	convertProfile(sl, p, dict, defaultCfg())

	require.Equal(t, 1, sl.LogRecords().Len())
	lr := sl.LogRecords().At(0)
	v, ok := lr.Attributes().Get("profile.id")
	require.True(t, ok)
	assert.Contains(t, v.Str(), "ab")
	assert.Contains(t, v.Str(), "cd")
}

// TestConvertProfile_ProfileID_Zero verifies profile.id is omitted when all-zero.
func TestConvertProfile_ProfileID_Zero(t *testing.T) {
	p, dict := makeProfile()
	p.Samples().AppendEmpty()

	sl := newScopeLogs()
	convertProfile(sl, p, dict, defaultCfg())

	lr := sl.LogRecords().At(0)
	_, ok := lr.Attributes().Get("profile.id")
	assert.False(t, ok)
}

// TestConvertProfile_DroppedAttributesCount verifies DroppedAttributesCount is propagated.
func TestConvertProfile_DroppedAttributesCount(t *testing.T) {
	p, dict := makeProfile()
	p.SetDroppedAttributesCount(7)
	p.Samples().AppendEmpty()

	sl := newScopeLogs()
	convertProfile(sl, p, dict, defaultCfg())

	lr := sl.LogRecords().At(0)
	assert.Equal(t, uint32(7), lr.DroppedAttributesCount())
}

// TestConvertProfile_Body_EmptyStack verifies empty body when stack is empty.
func TestConvertProfile_Body_EmptyStack(t *testing.T) {
	p, dict := makeProfile()
	s := p.Samples().AppendEmpty()
	s.SetStackIndex(0) // sentinel

	sl := newScopeLogs()
	convertProfile(sl, p, dict, defaultCfg())

	lr := sl.LogRecords().At(0)
	assert.Equal(t, "", lr.Body().Str())
}

// TestConvertProfile_IncludeStackFramesDetail verifies detail attributes are set.
func TestConvertProfile_IncludeStackFramesDetail(t *testing.T) {
	p, dict := makeProfile()
	dict.StringTable().Append("") // 0
	dict.StringTable().Append("main")
	dict.StringTable().Append("goroutine")
	fnMain := addFunction(dict, 1, 0, 0)
	fnGoroutine := addFunction(dict, 2, 0, 0)
	// leaf→root: [goroutine, main] (goroutine is leaf)
	locGoroutine := addLocation(dict, 0, 0, []int32{fnGoroutine})
	locMain := addLocation(dict, 0, 0, []int32{fnMain})
	stackIdx := addStack(dict, []int32{locGoroutine, locMain})

	s := p.Samples().AppendEmpty()
	s.SetStackIndex(stackIdx)

	cfg := defaultCfg()
	cfg.IncludeStackFramesDetail = true

	sl := newScopeLogs()
	convertProfile(sl, p, dict, cfg)

	lr := sl.LogRecords().At(0)
	frames, ok := lr.Attributes().Get("profile.stack.frames")
	require.True(t, ok)
	assert.Equal(t, 2, frames.Slice().Len())
	// root→leaf: main then goroutine.
	assert.Equal(t, "main", frames.Slice().At(0).Str())
	assert.Equal(t, "goroutine", frames.Slice().At(1).Str())
}

// TestConvertProfile_SampleType verifies sample type/unit attributes.
func TestConvertProfile_SampleType(t *testing.T) {
	p, dict := makeProfile()
	dict.StringTable().Append("") // 0
	dict.StringTable().Append("cpu")
	dict.StringTable().Append("nanoseconds")
	p.SampleType().SetTypeStrindex(1)
	p.SampleType().SetUnitStrindex(2)
	p.Samples().AppendEmpty()

	sl := newScopeLogs()
	convertProfile(sl, p, dict, defaultCfg())

	lr := sl.LogRecords().At(0)
	v, ok := lr.Attributes().Get("profile.sample.type")
	require.True(t, ok)
	assert.Equal(t, "cpu", v.Str())
	u, ok := lr.Attributes().Get("profile.sample.unit")
	require.True(t, ok)
	assert.Equal(t, "nanoseconds", u.Str())
}

// TestConvertProfile_PeriodInfo verifies period attributes.
func TestConvertProfile_PeriodInfo(t *testing.T) {
	p, dict := makeProfile()
	dict.StringTable().Append("") // 0
	dict.StringTable().Append("cpu")
	dict.StringTable().Append("nanoseconds")
	p.PeriodType().SetTypeStrindex(1)
	p.PeriodType().SetUnitStrindex(2)
	p.SetPeriod(10_000_000)
	p.Samples().AppendEmpty()

	sl := newScopeLogs()
	convertProfile(sl, p, dict, defaultCfg())

	lr := sl.LogRecords().At(0)
	v, ok := lr.Attributes().Get("profile.period")
	require.True(t, ok)
	assert.Equal(t, int64(10_000_000), v.Int())
}

// TestConvertProfile_Integration runs a realistic profile through the full conversion.
func TestConvertProfile_Integration(t *testing.T) {
	profiles := pprofile.NewProfiles()
	dict := profiles.Dictionary()

	// Build string table.
	dict.StringTable().Append("")            // 0
	dict.StringTable().Append("main")        // 1
	dict.StringTable().Append("handleReq")  // 2
	dict.StringTable().Append("cpu")         // 3
	dict.StringTable().Append("nanoseconds") // 4

	// Functions.
	fnMain := addFunction(dict, 1, 0, 0)
	fnHandle := addFunction(dict, 2, 0, 0)

	// Locations: leaf→root ordering.
	locHandle := addLocation(dict, 0, 0, []int32{fnHandle})
	locMain := addLocation(dict, 0, 0, []int32{fnMain})

	// Stack: [handleReq(leaf), main(root)].
	stackIdx := addStack(dict, []int32{locHandle, locMain})

	rp := profiles.ResourceProfiles().AppendEmpty()
	rp.Resource().Attributes().PutStr("service.name", "myservice")
	sp := rp.ScopeProfiles().AppendEmpty()
	sp.Scope().SetName("test-profiler")
	p := sp.Profiles().AppendEmpty()
	p.SetTime(pcommon.Timestamp(1_700_000_000_000_000_000))
	p.SetDurationNano(60_000_000_000)
	p.SetPeriod(10_000_000)
	p.PeriodType().SetTypeStrindex(3)
	p.PeriodType().SetUnitStrindex(4)
	p.SampleType().SetTypeStrindex(3)
	p.SampleType().SetUnitStrindex(4)

	var profileID pprofile.ProfileID
	profileID[0] = 0xa1
	p.SetProfileID(profileID)

	sample := p.Samples().AppendEmpty()
	sample.SetStackIndex(stackIdx)
	sample.Values().Append(42_000_000)

	logs := plog.NewLogs()
	rl := logs.ResourceLogs().AppendEmpty()
	rp.Resource().CopyTo(rl.Resource())
	sl := rl.ScopeLogs().AppendEmpty()
	sp.Scope().CopyTo(sl.Scope())

	convertProfile(sl, p, dict, defaultCfg())

	require.Equal(t, 1, sl.LogRecords().Len())
	lr := sl.LogRecords().At(0)

	// Body should be root→leaf: main;handleReq.
	assert.Equal(t, "main;handleReq", lr.Body().Str())
	assert.Equal(t, pcommon.Timestamp(1_700_000_000_000_000_000), lr.Timestamp())

	profileIDAttr, ok := lr.Attributes().Get("profile.id")
	require.True(t, ok)
	assert.Contains(t, profileIDAttr.Str(), "a1")

	vals, ok := lr.Attributes().Get("profile.sample.value")
	require.True(t, ok)
	assert.Equal(t, int64(42_000_000), vals.Slice().At(0).Int())

	svcName, ok := rl.Resource().Attributes().Get("service.name")
	require.True(t, ok)
	assert.Equal(t, "myservice", svcName.Str())

	assert.Equal(t, "test-profiler", sl.Scope().Name())
}
