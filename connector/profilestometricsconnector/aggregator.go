// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package profilestometricsconnector // import "github.com/open-telemetry/opentelemetry-collector-contrib/connector/profilestometricsconnector"

import (
	"sort"

	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pprofile"
)

// sampleTypeKey identifies a unique sample type for separate aggregation.
type sampleTypeKey struct {
	typ  string
	unit string
}

// accumEntry holds aggregated data for one unique stack within a sample type.
type accumEntry struct {
	stack        string
	leafFunction string
	value        int64
	sampleCount  int64
	// attrs holds merged profile+sample attributes when IncludeProfileAttributes is true.
	// For the simple (stack-only) aggregation, all samples with the same stack merge here,
	// so attrs from the LAST sample wins (acceptable trade-off for cardinality control).
	attrs pcommon.Map
}

// aggregator accumulates profile samples per batch and produces top-N results.
type aggregator struct {
	cfg  *Config
	// data[sampleTypeKey][stackString] -> *accumEntry
	data map[sampleTypeKey]map[string]*accumEntry
}

func newAggregator(cfg *Config) *aggregator {
	return &aggregator{
		cfg:  cfg,
		data: make(map[sampleTypeKey]map[string]*accumEntry),
	}
}

// addSample accumulates a single sample into the aggregator.
func (a *aggregator) addSample(
	stk sampleTypeKey,
	frames []frameDetail,
	sampleValue int64,
	profileAttrIndices pcommon.Int32Slice,
	sampleAttrIndices pcommon.Int32Slice,
	dict pprofile.ProfilesDictionary,
) {
	// Apply stack truncation.
	frames = truncateStackFromRoot(frames, a.cfg.MaxStackDepth)
	stackStr := buildStackBody(frames)
	leaf := leafFunction(frames)

	perType, ok := a.data[stk]
	if !ok {
		perType = make(map[string]*accumEntry)
		a.data[stk] = perType
	}

	entry, ok := perType[stackStr]
	if !ok {
		entry = &accumEntry{
			stack:        stackStr,
			leafFunction: leaf,
			attrs:        pcommon.NewMap(),
		}
		perType[stackStr] = entry
	}

	entry.value += sampleValue
	entry.sampleCount++

	if a.cfg.IncludeProfileAttributes {
		resolveAttributes(profileAttrIndices, sampleAttrIndices, dict, a.cfg, entry.attrs)
	}
}

// rankedEntry is an accumEntry with its rank position.
type rankedEntry struct {
	entry *accumEntry
}

// topN returns the top N entries (by value descending) for each sample type,
// plus an optional "other" entry summing everything outside top N.
type topNResult struct {
	sampleType sampleTypeKey
	top        []*accumEntry
	other      *accumEntry // nil if disabled or nothing outside top N
}

func (a *aggregator) results() []topNResult {
	var out []topNResult
	for stk, perType := range a.data {
		entries := make([]*accumEntry, 0, len(perType))
		for _, e := range perType {
			entries = append(entries, e)
		}
		// Sort by value descending.
		sort.Slice(entries, func(i, j int) bool {
			return entries[i].value > entries[j].value
		})

		n := a.cfg.TopN
		if n > len(entries) {
			n = len(entries)
		}

		res := topNResult{
			sampleType: stk,
			top:        entries[:n],
		}

		if a.cfg.IncludeOtherBucket && len(entries) > n {
			other := &accumEntry{
				stack:        "(other)",
				leafFunction: "(other)",
				attrs:        pcommon.NewMap(),
			}
			for _, e := range entries[n:] {
				other.value += e.value
				other.sampleCount += e.sampleCount
			}
			res.other = other
		}

		out = append(out, res)
	}
	// Sort results by sample type for deterministic output.
	sort.Slice(out, func(i, j int) bool {
		if out[i].sampleType.typ != out[j].sampleType.typ {
			return out[i].sampleType.typ < out[j].sampleType.typ
		}
		return out[i].sampleType.unit < out[j].sampleType.unit
	})
	return out
}

// sampleTotalValue computes the total value for a sample.
// If values is empty but timestamps exist, each timestamp counts as 1.
func sampleTotalValue(sample pprofile.Sample) int64 {
	vals := sample.Values()
	if vals.Len() > 0 {
		var total int64
		for i := 0; i < vals.Len(); i++ {
			total += vals.At(i)
		}
		return total
	}
	// Implicit value=1 per timestamp when no explicit values.
	return int64(sample.TimestampsUnixNano().Len())
}
