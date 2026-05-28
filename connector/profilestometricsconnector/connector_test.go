// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package profilestometricsconnector

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/connector"
	"go.opentelemetry.io/collector/connector/xconnector"
	"go.opentelemetry.io/collector/consumer/consumertest"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/pprofile"

	"github.com/open-telemetry/opentelemetry-collector-contrib/connector/profilestometricsconnector/internal/metadata"
)

func TestNewFactory(t *testing.T) {
	factory := NewFactory()
	assert.NotNil(t, factory)
	assert.Equal(t, component.MustNewType("profilestometrics"), factory.Type())
}

func TestConnector_Capabilities(t *testing.T) {
	sink := &consumertest.MetricsSink{}
	factory := NewFactory()
	conn, err := factory.CreateProfilesToMetrics(
		context.Background(),
		connector.Settings{ID: component.NewID(metadata.Type)},
		factory.CreateDefaultConfig(),
		sink,
	)
	require.NoError(t, err)
	assert.False(t, conn.Capabilities().MutatesData)
}

func TestConnector_StartStop(t *testing.T) {
	sink := &consumertest.MetricsSink{}
	factory := NewFactory()
	conn, err := factory.CreateProfilesToMetrics(
		context.Background(),
		connector.Settings{ID: component.NewID(metadata.Type)},
		factory.CreateDefaultConfig(),
		sink,
	)
	require.NoError(t, err)
	require.NoError(t, conn.Start(context.Background(), nil))
	require.NoError(t, conn.Shutdown(context.Background()))
}

func TestFactory_ProfilesToMetricsStability(t *testing.T) {
	factory := NewFactory().(xconnector.Factory)
	assert.Equal(t, component.StabilityLevelAlpha, factory.ProfilesToMetricsStability())
}

func TestConnector_ConsumeProfiles_Basic(t *testing.T) {
	sink := &consumertest.MetricsSink{}
	factory := NewFactory()
	cfg := factory.CreateDefaultConfig().(*Config)
	cfg.TopN = 10

	conn, err := factory.CreateProfilesToMetrics(
		context.Background(),
		connector.Settings{ID: component.NewID(metadata.Type)},
		cfg,
		sink,
	)
	require.NoError(t, err)

	profiles := pprofile.NewProfiles()
	dict := profiles.Dictionary()
	dict.StringTable().Append("")            // 0
	dict.StringTable().Append("main")        // 1
	dict.StringTable().Append("handleReq")   // 2
	dict.StringTable().Append("cpu")         // 3
	dict.StringTable().Append("nanoseconds") // 4
	ensureSentinels(dict)

	fnMain := addFunction(dict, 1, 0, 0)
	fnHandle := addFunction(dict, 2, 0, 0)
	locHandle := addLocation(dict, 0, 0, []int32{fnHandle})
	locMain := addLocation(dict, 0, 0, []int32{fnMain})
	stackIdx := addStack(dict, []int32{locHandle, locMain}) // leaf=handleReq, root=main

	rp := profiles.ResourceProfiles().AppendEmpty()
	rp.Resource().Attributes().PutStr("service.name", "myservice")
	sp := rp.ScopeProfiles().AppendEmpty()
	sp.Scope().SetName("test-profiler")
	p := sp.Profiles().AppendEmpty()
	p.SetTime(pcommon.Timestamp(1_000_000))
	p.SetDurationNano(500_000)
	p.SampleType().SetTypeStrindex(3)
	p.SampleType().SetUnitStrindex(4)

	sample := p.Samples().AppendEmpty()
	sample.SetStackIndex(stackIdx)
	sample.Values().Append(42_000_000)

	err = conn.ConsumeProfiles(context.Background(), profiles)
	require.NoError(t, err)

	require.Equal(t, 1, len(sink.AllMetrics()))
	md := sink.AllMetrics()[0]
	require.Equal(t, 1, md.ResourceMetrics().Len())

	rm := md.ResourceMetrics().At(0)
	svcName, ok := rm.Resource().Attributes().Get("service.name")
	require.True(t, ok)
	assert.Equal(t, "myservice", svcName.Str())

	require.Equal(t, 1, rm.ScopeMetrics().Len())
	sm := rm.ScopeMetrics().At(0)
	assert.Equal(t, "test-profiler", sm.Scope().Name())

	require.Equal(t, 1, sm.Metrics().Len())
	m := sm.Metrics().At(0)
	assert.Equal(t, "profile.cpu.nanoseconds", m.Name())
	assert.Equal(t, "nanoseconds", m.Unit())
	assert.Equal(t, pmetric.MetricTypeSum, m.Type())

	sum := m.Sum()
	assert.True(t, sum.IsMonotonic())
	assert.Equal(t, pmetric.AggregationTemporalityDelta, sum.AggregationTemporality())
	require.Equal(t, 1, sum.DataPoints().Len())

	dp := sum.DataPoints().At(0)
	assert.Equal(t, int64(42_000_000), dp.IntValue())

	stackAttr, ok := dp.Attributes().Get("profile.stack")
	require.True(t, ok)
	assert.Equal(t, "main;handleReq", stackAttr.Str())

	leafAttr, ok := dp.Attributes().Get("profile.leaf_function")
	require.True(t, ok)
	assert.Equal(t, "handleReq", leafAttr.Str())
}

func TestConnector_ConsumeProfiles_TopN_WithOther(t *testing.T) {
	sink := &consumertest.MetricsSink{}
	factory := NewFactory()
	cfg := factory.CreateDefaultConfig().(*Config)
	cfg.TopN = 2

	conn, err := factory.CreateProfilesToMetrics(
		context.Background(),
		connector.Settings{ID: component.NewID(metadata.Type)},
		cfg,
		sink,
	)
	require.NoError(t, err)

	profiles := pprofile.NewProfiles()
	dict := profiles.Dictionary()
	dict.StringTable().Append("")         // 0
	dict.StringTable().Append("funcA")    // 1
	dict.StringTable().Append("funcB")    // 2
	dict.StringTable().Append("funcC")    // 3
	dict.StringTable().Append("cpu")      // 4
	dict.StringTable().Append("ns")       // 5
	ensureSentinels(dict)

	fnA := addFunction(dict, 1, 0, 0)
	fnB := addFunction(dict, 2, 0, 0)
	fnC := addFunction(dict, 3, 0, 0)
	locA := addLocation(dict, 0, 0, []int32{fnA})
	locB := addLocation(dict, 0, 0, []int32{fnB})
	locC := addLocation(dict, 0, 0, []int32{fnC})
	stackA := addStack(dict, []int32{locA})
	stackB := addStack(dict, []int32{locB})
	stackC := addStack(dict, []int32{locC})

	rp := profiles.ResourceProfiles().AppendEmpty()
	sp := rp.ScopeProfiles().AppendEmpty()
	p := sp.Profiles().AppendEmpty()
	p.SetTime(pcommon.Timestamp(1000))
	p.SetDurationNano(100)
	p.SampleType().SetTypeStrindex(4)
	p.SampleType().SetUnitStrindex(5)

	s1 := p.Samples().AppendEmpty()
	s1.SetStackIndex(stackA)
	s1.Values().Append(90)

	s2 := p.Samples().AppendEmpty()
	s2.SetStackIndex(stackB)
	s2.Values().Append(50)

	s3 := p.Samples().AppendEmpty()
	s3.SetStackIndex(stackC)
	s3.Values().Append(10)

	err = conn.ConsumeProfiles(context.Background(), profiles)
	require.NoError(t, err)

	md := sink.AllMetrics()[0]
	sm := md.ResourceMetrics().At(0).ScopeMetrics().At(0)
	m := sm.Metrics().At(0)
	sum := m.Sum()

	// Top 2 + 1 other = 3 data points.
	require.Equal(t, 3, sum.DataPoints().Len())

	// Find the "other" data point.
	var otherDP pmetric.NumberDataPoint
	var foundOther bool
	for i := 0; i < sum.DataPoints().Len(); i++ {
		dp := sum.DataPoints().At(i)
		if v, ok := dp.Attributes().Get("profile.stack"); ok && v.Str() == "(other)" {
			otherDP = dp
			foundOther = true
		}
	}
	require.True(t, foundOther)
	assert.Equal(t, int64(10), otherDP.IntValue())
}

func TestConnector_ConsumeProfiles_StackTruncation(t *testing.T) {
	sink := &consumertest.MetricsSink{}
	factory := NewFactory()
	cfg := factory.CreateDefaultConfig().(*Config)
	cfg.MaxStackDepth = 1

	conn, err := factory.CreateProfilesToMetrics(
		context.Background(),
		connector.Settings{ID: component.NewID(metadata.Type)},
		cfg,
		sink,
	)
	require.NoError(t, err)

	profiles := pprofile.NewProfiles()
	dict := profiles.Dictionary()
	dict.StringTable().Append("")      // 0
	dict.StringTable().Append("main")  // 1
	dict.StringTable().Append("leaf")  // 2
	dict.StringTable().Append("cpu")   // 3
	dict.StringTable().Append("ns")    // 4
	ensureSentinels(dict)

	fnMain := addFunction(dict, 1, 0, 0)
	fnLeaf := addFunction(dict, 2, 0, 0)
	locLeaf := addLocation(dict, 0, 0, []int32{fnLeaf})
	locMain := addLocation(dict, 0, 0, []int32{fnMain})
	stackIdx := addStack(dict, []int32{locLeaf, locMain})

	rp := profiles.ResourceProfiles().AppendEmpty()
	sp := rp.ScopeProfiles().AppendEmpty()
	p := sp.Profiles().AppendEmpty()
	p.SetTime(pcommon.Timestamp(1000))
	p.SampleType().SetTypeStrindex(3)
	p.SampleType().SetUnitStrindex(4)
	s := p.Samples().AppendEmpty()
	s.SetStackIndex(stackIdx)
	s.Values().Append(100)

	err = conn.ConsumeProfiles(context.Background(), profiles)
	require.NoError(t, err)

	md := sink.AllMetrics()[0]
	dp := md.ResourceMetrics().At(0).ScopeMetrics().At(0).Metrics().At(0).Sum().DataPoints().At(0)

	stackAttr, ok := dp.Attributes().Get("profile.stack")
	require.True(t, ok)
	assert.Equal(t, "...;leaf", stackAttr.Str())
}

func TestConnector_ConsumeProfiles_MultipleSampleTypes(t *testing.T) {
	sink := &consumertest.MetricsSink{}
	factory := NewFactory()
	cfg := factory.CreateDefaultConfig().(*Config)

	conn, err := factory.CreateProfilesToMetrics(
		context.Background(),
		connector.Settings{ID: component.NewID(metadata.Type)},
		cfg,
		sink,
	)
	require.NoError(t, err)

	profiles := pprofile.NewProfiles()
	dict := profiles.Dictionary()
	dict.StringTable().Append("")              // 0
	dict.StringTable().Append("func")          // 1
	dict.StringTable().Append("cpu")           // 2
	dict.StringTable().Append("nanoseconds")   // 3
	dict.StringTable().Append("alloc_objects") // 4
	dict.StringTable().Append("count")         // 5
	ensureSentinels(dict)

	fn := addFunction(dict, 1, 0, 0)
	loc := addLocation(dict, 0, 0, []int32{fn})
	stackIdx := addStack(dict, []int32{loc})

	rp := profiles.ResourceProfiles().AppendEmpty()
	sp := rp.ScopeProfiles().AppendEmpty()

	// CPU profile
	p1 := sp.Profiles().AppendEmpty()
	p1.SetTime(pcommon.Timestamp(1000))
	p1.SampleType().SetTypeStrindex(2)
	p1.SampleType().SetUnitStrindex(3)
	s1 := p1.Samples().AppendEmpty()
	s1.SetStackIndex(stackIdx)
	s1.Values().Append(100)

	// Alloc profile
	p2 := sp.Profiles().AppendEmpty()
	p2.SetTime(pcommon.Timestamp(2000))
	p2.SampleType().SetTypeStrindex(4)
	p2.SampleType().SetUnitStrindex(5)
	s2 := p2.Samples().AppendEmpty()
	s2.SetStackIndex(stackIdx)
	s2.Values().Append(5)

	err = conn.ConsumeProfiles(context.Background(), profiles)
	require.NoError(t, err)

	md := sink.AllMetrics()[0]
	sm := md.ResourceMetrics().At(0).ScopeMetrics().At(0)
	require.Equal(t, 2, sm.Metrics().Len())

	// Sorted by type name: alloc_objects < cpu
	m0 := sm.Metrics().At(0)
	m1 := sm.Metrics().At(1)
	assert.Equal(t, "profile.alloc_objects.count", m0.Name())
	assert.Equal(t, "profile.cpu.nanoseconds", m1.Name())
}

func TestConnector_ConsumeProfiles_EmptyInput(t *testing.T) {
	sink := &consumertest.MetricsSink{}
	factory := NewFactory()

	conn, err := factory.CreateProfilesToMetrics(
		context.Background(),
		connector.Settings{ID: component.NewID(metadata.Type)},
		factory.CreateDefaultConfig(),
		sink,
	)
	require.NoError(t, err)

	profiles := pprofile.NewProfiles()
	err = conn.ConsumeProfiles(context.Background(), profiles)
	require.NoError(t, err)

	require.Equal(t, 1, len(sink.AllMetrics()))
}

func TestConnector_ConsumeProfiles_AggregationAcrossSamples(t *testing.T) {
	sink := &consumertest.MetricsSink{}
	factory := NewFactory()
	cfg := factory.CreateDefaultConfig().(*Config)

	conn, err := factory.CreateProfilesToMetrics(
		context.Background(),
		connector.Settings{ID: component.NewID(metadata.Type)},
		cfg,
		sink,
	)
	require.NoError(t, err)

	profiles := pprofile.NewProfiles()
	dict := profiles.Dictionary()
	dict.StringTable().Append("")     // 0
	dict.StringTable().Append("func") // 1
	dict.StringTable().Append("cpu")  // 2
	dict.StringTable().Append("ns")   // 3
	ensureSentinels(dict)

	fn := addFunction(dict, 1, 0, 0)
	loc := addLocation(dict, 0, 0, []int32{fn})
	stackIdx := addStack(dict, []int32{loc})

	rp := profiles.ResourceProfiles().AppendEmpty()
	sp := rp.ScopeProfiles().AppendEmpty()
	p := sp.Profiles().AppendEmpty()
	p.SetTime(pcommon.Timestamp(1000))
	p.SampleType().SetTypeStrindex(2)
	p.SampleType().SetUnitStrindex(3)

	// 3 samples with the same stack.
	for _, v := range []int64{10, 20, 30} {
		s := p.Samples().AppendEmpty()
		s.SetStackIndex(stackIdx)
		s.Values().Append(v)
	}

	err = conn.ConsumeProfiles(context.Background(), profiles)
	require.NoError(t, err)

	md := sink.AllMetrics()[0]
	dp := md.ResourceMetrics().At(0).ScopeMetrics().At(0).Metrics().At(0).Sum().DataPoints().At(0)
	// Should be aggregated: 10+20+30 = 60
	assert.Equal(t, int64(60), dp.IntValue())
}

func TestConnector_ConsumeProfiles_Timestamps(t *testing.T) {
	sink := &consumertest.MetricsSink{}
	factory := NewFactory()
	cfg := factory.CreateDefaultConfig().(*Config)

	conn, err := factory.CreateProfilesToMetrics(
		context.Background(),
		connector.Settings{ID: component.NewID(metadata.Type)},
		cfg,
		sink,
	)
	require.NoError(t, err)

	profiles := pprofile.NewProfiles()
	dict := profiles.Dictionary()
	dict.StringTable().Append("")    // 0
	dict.StringTable().Append("fn")  // 1
	dict.StringTable().Append("cpu") // 2
	dict.StringTable().Append("ns")  // 3

	fn := addFunction(dict, 1, 0, 0)
	loc := addLocation(dict, 0, 0, []int32{fn})
	stackIdx := addStack(dict, []int32{loc})

	rp := profiles.ResourceProfiles().AppendEmpty()
	sp := rp.ScopeProfiles().AppendEmpty()

	p1 := sp.Profiles().AppendEmpty()
	p1.SetTime(pcommon.Timestamp(1000))
	p1.SetDurationNano(500)
	p1.SampleType().SetTypeStrindex(2)
	p1.SampleType().SetUnitStrindex(3)
	s1 := p1.Samples().AppendEmpty()
	s1.SetStackIndex(stackIdx)
	s1.Values().Append(10)

	p2 := sp.Profiles().AppendEmpty()
	p2.SetTime(pcommon.Timestamp(2000))
	p2.SetDurationNano(600)
	p2.SampleType().SetTypeStrindex(2)
	p2.SampleType().SetUnitStrindex(3)
	s2 := p2.Samples().AppendEmpty()
	s2.SetStackIndex(stackIdx)
	s2.Values().Append(20)

	err = conn.ConsumeProfiles(context.Background(), profiles)
	require.NoError(t, err)

	md := sink.AllMetrics()[0]
	dp := md.ResourceMetrics().At(0).ScopeMetrics().At(0).Metrics().At(0).Sum().DataPoints().At(0)

	// StartTimestamp = min(1000, 2000) = 1000
	assert.Equal(t, pcommon.Timestamp(1000), dp.StartTimestamp())
	// Timestamp = max(1000+500, 2000+600) = 2600
	assert.Equal(t, pcommon.Timestamp(2600), dp.Timestamp())
}
