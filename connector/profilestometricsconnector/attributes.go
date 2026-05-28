// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package profilestometricsconnector // import "github.com/open-telemetry/opentelemetry-collector-contrib/connector/profilestometricsconnector"

import (
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pprofile"
)

// resolveAttributes resolves attribute indices from the AttributeTable into a pcommon.Map.
// Profile-level attributes are applied first, then sample-level (sample wins on collision).
func resolveAttributes(
	profileIndices pcommon.Int32Slice,
	sampleIndices pcommon.Int32Slice,
	dict pprofile.ProfilesDictionary,
	cfg *Config,
	dest pcommon.Map,
) {
	applyAttributeIndices(profileIndices, dict, cfg, dest)
	applyAttributeIndices(sampleIndices, dict, cfg, dest)
}

func applyAttributeIndices(
	indices pcommon.Int32Slice,
	dict pprofile.ProfilesDictionary,
	cfg *Config,
	dest pcommon.Map,
) {
	for i := 0; i < indices.Len(); i++ {
		idx := indices.At(i)
		if idx == 0 || int(idx) >= dict.AttributeTable().Len() {
			continue
		}
		kvu := dict.AttributeTable().At(int(idx))
		key := tableStr(dict, kvu.KeyStrindex())
		if key == "" {
			continue
		}
		kvu.Value().CopyTo(dest.PutEmpty(key))
		if kvu.UnitStrindex() != 0 {
			unit := tableStr(dict, kvu.UnitStrindex())
			if unit != "" {
				dest.PutStr(key+cfg.UnitAttributeSuffix, unit)
			}
		}
	}
}
