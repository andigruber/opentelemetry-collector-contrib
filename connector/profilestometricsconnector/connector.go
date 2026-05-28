// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package profilestometricsconnector // import "github.com/open-telemetry/opentelemetry-collector-contrib/connector/profilestometricsconnector"

import (
	"context"
	"fmt"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/pprofile"
)

type profilesToMetricsConnector struct {
	cfg      *Config
	consumer consumer.Metrics
	component.StartFunc
	component.ShutdownFunc
}

func (c *profilesToMetricsConnector) Capabilities() consumer.Capabilities {
	return consumer.Capabilities{MutatesData: false}
}

func (c *profilesToMetricsConnector) ConsumeProfiles(ctx context.Context, profiles pprofile.Profiles) error {
	metrics := pmetric.NewMetrics()
	dict := profiles.Dictionary()

	for i := 0; i < profiles.ResourceProfiles().Len(); i++ {
		rp := profiles.ResourceProfiles().At(i)
		rm := metrics.ResourceMetrics().AppendEmpty()
		rp.Resource().CopyTo(rm.Resource())
		rm.SetSchemaUrl(rp.SchemaUrl())

		for j := 0; j < rp.ScopeProfiles().Len(); j++ {
			sp := rp.ScopeProfiles().At(j)
			sm := rm.ScopeMetrics().AppendEmpty()
			sp.Scope().CopyTo(sm.Scope())
			sm.SetSchemaUrl(sp.SchemaUrl())

			agg := newAggregator(c.cfg)

			// Track timestamps for start/end time.
			var minTime, maxTime pcommon.Timestamp

			for k := 0; k < sp.Profiles().Len(); k++ {
				p := sp.Profiles().At(k)
				profileTime := p.Time()
				endTime := pcommon.Timestamp(uint64(profileTime) + p.DurationNano())

				if minTime == 0 || profileTime < minTime {
					minTime = profileTime
				}
				if endTime > maxTime {
					maxTime = endTime
				}

				stk := sampleTypeKey{
					typ:  tableStr(dict, p.SampleType().TypeStrindex()),
					unit: tableStr(dict, p.SampleType().UnitStrindex()),
				}

				profileAttrIndices := p.AttributeIndices()

				for si := 0; si < p.Samples().Len(); si++ {
					sample := p.Samples().At(si)
					frames := resolveStack(sample.StackIndex(), dict)
					totalVal := sampleTotalValue(sample)

					agg.addSample(stk, frames, totalVal, profileAttrIndices, sample.AttributeIndices(), dict)
				}
			}

			// Emit aggregated metrics.
			results := agg.results()
			for _, res := range results {
				m := sm.Metrics().AppendEmpty()
				m.SetName(metricName(res.sampleType))
				m.SetUnit(res.sampleType.unit)

				sum := m.SetEmptySum()
				sum.SetIsMonotonic(true)
				sum.SetAggregationTemporality(pmetric.AggregationTemporalityDelta)

				emitEntries := res.top
				if res.other != nil {
					emitEntries = append(emitEntries, res.other)
				}

				for _, entry := range emitEntries {
					dp := sum.DataPoints().AppendEmpty()
					dp.SetIntValue(entry.value)
					dp.SetStartTimestamp(minTime)
					dp.SetTimestamp(maxTime)

					dp.Attributes().PutStr("profile.stack", entry.stack)
					dp.Attributes().PutStr("profile.leaf_function", entry.leafFunction)

					if c.cfg.IncludeProfileAttributes {
						entry.attrs.Range(func(k string, v pcommon.Value) bool {
							v.CopyTo(dp.Attributes().PutEmpty(k))
							return true
						})
					}
				}
			}
		}
	}

	return c.consumer.ConsumeMetrics(ctx, metrics)
}

// metricName builds the metric name from the sample type key.
func metricName(stk sampleTypeKey) string {
	typ := stk.typ
	unit := stk.unit
	if typ == "" {
		typ = "unknown"
	}
	if unit == "" {
		unit = "unknown"
	}
	return fmt.Sprintf("profile.%s.%s", typ, unit)
}
