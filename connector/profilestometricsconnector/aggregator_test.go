// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package profilestometricsconnector

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pprofile"
)

func defaultCfg() *Config {
	return &Config{
		TopN:                100,
		IncludeOtherBucket:  true,
		UnitAttributeSuffix: "#unit",
	}
}

// --- helpers for building dictionary entries ---

func addFunction(dict pprofile.ProfilesDictionary, nameIdx, sysNameIdx, filenameIdx int32) int32 {
	fn := dict.FunctionTable().AppendEmpty()
	fn.SetNameStrindex(nameIdx)
	fn.SetSystemNameStrindex(sysNameIdx)
	fn.SetFilenameStrindex(filenameIdx)
	return int32(dict.FunctionTable().Len() - 1)
}

func addLocation(dict pprofile.ProfilesDictionary, mappingIdx int32, addr uint64, funcIndices []int32) int32 {
	loc := dict.LocationTable().AppendEmpty()
	loc.SetMappingIndex(mappingIdx)
	loc.SetAddress(addr)
	for _, fi := range funcIndices {
		ln := loc.Lines().AppendEmpty()
		ln.SetFunctionIndex(fi)
	}
	return int32(dict.LocationTable().Len() - 1)
}

func addStack(dict pprofile.ProfilesDictionary, locIndices []int32) int32 {
	stack := dict.StackTable().AppendEmpty()
	for _, li := range locIndices {
		stack.LocationIndices().Append(li)
	}
	return int32(dict.StackTable().Len() - 1)
}

func ensureSentinels(dict pprofile.ProfilesDictionary) {
	if dict.StringTable().Len() == 0 {
		dict.StringTable().Append("") // 0 sentinel
	}
	if dict.FunctionTable().Len() == 0 {
		dict.FunctionTable().AppendEmpty() // 0 sentinel
	}
	if dict.LocationTable().Len() == 0 {
		dict.LocationTable().AppendEmpty() // 0 sentinel
	}
	if dict.StackTable().Len() == 0 {
		dict.StackTable().AppendEmpty() // 0 sentinel
	}
	if dict.LinkTable().Len() == 0 {
		dict.LinkTable().AppendEmpty() // 0 sentinel
	}
	if dict.MappingTable().Len() == 0 {
		dict.MappingTable().AppendEmpty() // 0 sentinel
	}
	if dict.AttributeTable().Len() == 0 {
		dict.AttributeTable().AppendEmpty() // 0 sentinel
	}
}

// --- Aggregator tests ---

func TestAggregator_BasicTopN(t *testing.T) {
	cfg := defaultCfg()
	cfg.TopN = 2
	agg := newAggregator(cfg)

	profiles := pprofile.NewProfiles()
	dict := profiles.Dictionary()
	dict.StringTable().Append("") // 0

	stk := sampleTypeKey{typ: "cpu", unit: "nanoseconds"}

	// Add 3 stacks with different values.
	f1 := []frameDetail{{label: "main"}, {label: "db.Query"}}
	f2 := []frameDetail{{label: "main"}, {label: "json.Marshal"}}
	f3 := []frameDetail{{label: "main"}, {label: "log.Write"}}

	agg.addSample(stk, f1, 90, pcommon.NewInt32Slice(), pcommon.NewInt32Slice(), dict)
	agg.addSample(stk, f2, 50, pcommon.NewInt32Slice(), pcommon.NewInt32Slice(), dict)
	agg.addSample(stk, f3, 10, pcommon.NewInt32Slice(), pcommon.NewInt32Slice(), dict)

	results := agg.results()
	require.Len(t, results, 1)
	res := results[0]
	assert.Equal(t, stk, res.sampleType)
	require.Len(t, res.top, 2)

	// Top should be sorted by value descending.
	assert.Equal(t, int64(90), res.top[0].value)
	assert.Equal(t, "main;db.Query", res.top[0].stack)
	assert.Equal(t, int64(50), res.top[1].value)

	// Other bucket should have the remaining.
	require.NotNil(t, res.other)
	assert.Equal(t, int64(10), res.other.value)
	assert.Equal(t, "(other)", res.other.stack)
}

func TestAggregator_SameStack_Aggregates(t *testing.T) {
	cfg := defaultCfg()
	agg := newAggregator(cfg)

	profiles := pprofile.NewProfiles()
	dict := profiles.Dictionary()
	dict.StringTable().Append("")

	stk := sampleTypeKey{typ: "cpu", unit: "ns"}
	frames := []frameDetail{{label: "main"}, {label: "foo"}}

	agg.addSample(stk, frames, 10, pcommon.NewInt32Slice(), pcommon.NewInt32Slice(), dict)
	agg.addSample(stk, frames, 20, pcommon.NewInt32Slice(), pcommon.NewInt32Slice(), dict)
	agg.addSample(stk, frames, 30, pcommon.NewInt32Slice(), pcommon.NewInt32Slice(), dict)

	results := agg.results()
	require.Len(t, results, 1)
	require.Len(t, results[0].top, 1)
	assert.Equal(t, int64(60), results[0].top[0].value)
	assert.Equal(t, int64(3), results[0].top[0].sampleCount)
}

func TestAggregator_NoOtherBucket(t *testing.T) {
	cfg := defaultCfg()
	cfg.TopN = 1
	cfg.IncludeOtherBucket = false
	agg := newAggregator(cfg)

	profiles := pprofile.NewProfiles()
	dict := profiles.Dictionary()
	dict.StringTable().Append("")

	stk := sampleTypeKey{typ: "cpu", unit: "ns"}
	agg.addSample(stk, []frameDetail{{label: "a"}}, 100, pcommon.NewInt32Slice(), pcommon.NewInt32Slice(), dict)
	agg.addSample(stk, []frameDetail{{label: "b"}}, 50, pcommon.NewInt32Slice(), pcommon.NewInt32Slice(), dict)

	results := agg.results()
	require.Len(t, results, 1)
	require.Len(t, results[0].top, 1)
	assert.Nil(t, results[0].other)
}

func TestAggregator_MultipleSampleTypes(t *testing.T) {
	cfg := defaultCfg()
	agg := newAggregator(cfg)

	profiles := pprofile.NewProfiles()
	dict := profiles.Dictionary()
	dict.StringTable().Append("")

	cpu := sampleTypeKey{typ: "cpu", unit: "nanoseconds"}
	alloc := sampleTypeKey{typ: "alloc_objects", unit: "count"}

	agg.addSample(cpu, []frameDetail{{label: "main"}}, 100, pcommon.NewInt32Slice(), pcommon.NewInt32Slice(), dict)
	agg.addSample(alloc, []frameDetail{{label: "main"}}, 5, pcommon.NewInt32Slice(), pcommon.NewInt32Slice(), dict)

	results := agg.results()
	require.Len(t, results, 2)
	// Sorted by type: alloc_objects < cpu
	assert.Equal(t, "alloc_objects", results[0].sampleType.typ)
	assert.Equal(t, "cpu", results[1].sampleType.typ)
}

func TestAggregator_EmptyStack(t *testing.T) {
	cfg := defaultCfg()
	agg := newAggregator(cfg)

	profiles := pprofile.NewProfiles()
	dict := profiles.Dictionary()
	dict.StringTable().Append("")

	stk := sampleTypeKey{typ: "cpu", unit: "ns"}
	agg.addSample(stk, nil, 10, pcommon.NewInt32Slice(), pcommon.NewInt32Slice(), dict)

	results := agg.results()
	require.Len(t, results, 1)
	assert.Equal(t, "", results[0].top[0].stack)
	assert.Equal(t, "", results[0].top[0].leafFunction)
}

func TestAggregator_TopN_ExceedsEntries(t *testing.T) {
	cfg := defaultCfg()
	cfg.TopN = 100
	agg := newAggregator(cfg)

	profiles := pprofile.NewProfiles()
	dict := profiles.Dictionary()
	dict.StringTable().Append("")

	stk := sampleTypeKey{typ: "cpu", unit: "ns"}
	agg.addSample(stk, []frameDetail{{label: "only"}}, 42, pcommon.NewInt32Slice(), pcommon.NewInt32Slice(), dict)

	results := agg.results()
	require.Len(t, results, 1)
	require.Len(t, results[0].top, 1)
	assert.Nil(t, results[0].other) // nothing outside top N
}

func TestAggregator_OtherBucket_SumsCorrectly(t *testing.T) {
	cfg := defaultCfg()
	cfg.TopN = 1
	agg := newAggregator(cfg)

	profiles := pprofile.NewProfiles()
	dict := profiles.Dictionary()
	dict.StringTable().Append("")

	stk := sampleTypeKey{typ: "cpu", unit: "ns"}
	agg.addSample(stk, []frameDetail{{label: "a"}}, 100, pcommon.NewInt32Slice(), pcommon.NewInt32Slice(), dict)
	agg.addSample(stk, []frameDetail{{label: "b"}}, 30, pcommon.NewInt32Slice(), pcommon.NewInt32Slice(), dict)
	agg.addSample(stk, []frameDetail{{label: "c"}}, 20, pcommon.NewInt32Slice(), pcommon.NewInt32Slice(), dict)
	agg.addSample(stk, []frameDetail{{label: "d"}}, 5, pcommon.NewInt32Slice(), pcommon.NewInt32Slice(), dict)

	results := agg.results()
	res := results[0]
	require.Len(t, res.top, 1)
	assert.Equal(t, int64(100), res.top[0].value)
	require.NotNil(t, res.other)
	assert.Equal(t, int64(55), res.other.value) // 30+20+5
	assert.Equal(t, int64(3), res.other.sampleCount)
}

// --- Stack truncation tests ---

func TestTruncateStackFromRoot(t *testing.T) {
	frames := []frameDetail{
		{label: "main"},
		{label: "server.Serve"},
		{label: "handler.Process"},
		{label: "db.Query"},
	}

	truncated := truncateStackFromRoot(frames, 2)
	require.Len(t, truncated, 3) // "..." + 2 leaf frames
	assert.Equal(t, "...", truncated[0].label)
	assert.Equal(t, "handler.Process", truncated[1].label)
	assert.Equal(t, "db.Query", truncated[2].label)
}

func TestTruncateStackFromRoot_NoTruncation(t *testing.T) {
	frames := []frameDetail{{label: "a"}, {label: "b"}}
	result := truncateStackFromRoot(frames, 5)
	assert.Equal(t, frames, result)
}

func TestTruncateStackFromRoot_ZeroDepth(t *testing.T) {
	frames := []frameDetail{{label: "a"}, {label: "b"}}
	result := truncateStackFromRoot(frames, 0)
	assert.Equal(t, frames, result)
}

func TestTruncateStack_InAggregator(t *testing.T) {
	cfg := defaultCfg()
	cfg.MaxStackDepth = 2
	agg := newAggregator(cfg)

	profiles := pprofile.NewProfiles()
	dict := profiles.Dictionary()
	dict.StringTable().Append("")

	stk := sampleTypeKey{typ: "cpu", unit: "ns"}
	frames := []frameDetail{
		{label: "main"},
		{label: "server.Serve"},
		{label: "handler.Process"},
		{label: "db.Query"},
	}

	agg.addSample(stk, frames, 100, pcommon.NewInt32Slice(), pcommon.NewInt32Slice(), dict)

	results := agg.results()
	require.Len(t, results, 1)
	// Stack should be truncated: ...;handler.Process;db.Query
	assert.Equal(t, "...;handler.Process;db.Query", results[0].top[0].stack)
	assert.Equal(t, "db.Query", results[0].top[0].leafFunction)
}

func TestTruncateStack_MergesSimilarStacks(t *testing.T) {
	cfg := defaultCfg()
	cfg.MaxStackDepth = 1
	agg := newAggregator(cfg)

	profiles := pprofile.NewProfiles()
	dict := profiles.Dictionary()
	dict.StringTable().Append("")

	stk := sampleTypeKey{typ: "cpu", unit: "ns"}
	// Two different deep stacks but same leaf.
	frames1 := []frameDetail{{label: "main"}, {label: "pathA"}, {label: "db.Query"}}
	frames2 := []frameDetail{{label: "main"}, {label: "pathB"}, {label: "db.Query"}}

	agg.addSample(stk, frames1, 40, pcommon.NewInt32Slice(), pcommon.NewInt32Slice(), dict)
	agg.addSample(stk, frames2, 60, pcommon.NewInt32Slice(), pcommon.NewInt32Slice(), dict)

	results := agg.results()
	require.Len(t, results, 1)
	// Both should merge into "...;db.Query" since truncation makes them identical.
	require.Len(t, results[0].top, 1)
	assert.Equal(t, int64(100), results[0].top[0].value)
	assert.Equal(t, "...;db.Query", results[0].top[0].stack)
}

// --- sampleTotalValue tests ---

func TestSampleTotalValue_WithValues(t *testing.T) {
	profiles := pprofile.NewProfiles()
	rp := profiles.ResourceProfiles().AppendEmpty()
	sp := rp.ScopeProfiles().AppendEmpty()
	p := sp.Profiles().AppendEmpty()
	s := p.Samples().AppendEmpty()
	s.Values().Append(10)
	s.Values().Append(20)
	s.Values().Append(30)
	assert.Equal(t, int64(60), sampleTotalValue(s))
}

func TestSampleTotalValue_EmptyValues_WithTimestamps(t *testing.T) {
	profiles := pprofile.NewProfiles()
	rp := profiles.ResourceProfiles().AppendEmpty()
	sp := rp.ScopeProfiles().AppendEmpty()
	p := sp.Profiles().AppendEmpty()
	s := p.Samples().AppendEmpty()
	s.TimestampsUnixNano().Append(100)
	s.TimestampsUnixNano().Append(200)
	assert.Equal(t, int64(2), sampleTotalValue(s))
}

// --- metricName tests ---

func TestMetricName(t *testing.T) {
	assert.Equal(t, "profile.cpu.nanoseconds", metricName(sampleTypeKey{typ: "cpu", unit: "nanoseconds"}))
	assert.Equal(t, "profile.unknown.unknown", metricName(sampleTypeKey{}))
	assert.Equal(t, "profile.cpu.unknown", metricName(sampleTypeKey{typ: "cpu"}))
}
