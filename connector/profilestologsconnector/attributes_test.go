// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package profilestologsconnector

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pprofile"
)

func defaultCfg() *Config {
	return &Config{
		MappingStrategy:     MappingStrategyOnePerTimestamp,
		UnitAttributeSuffix: "#unit",
	}
}

func TestResolveAttributes_Empty(t *testing.T) {
	dict := pprofile.NewProfilesDictionary()
	dict.StringTable().Append("")
	cfg := defaultCfg()
	dest := pcommon.NewMap()
	resolveAttributes(pcommon.NewInt32Slice(), pcommon.NewInt32Slice(), dict, cfg, dest)
	assert.Equal(t, 0, dest.Len())
}

func TestResolveAttributes_Scalar(t *testing.T) {
	dict := buildDictWithStrings("mykey", "myval")
	// AttributeTable index 0 is sentinel.
	dict.AttributeTable().AppendEmpty() // sentinel at 0
	kvu := dict.AttributeTable().AppendEmpty()
	kvu.SetKeyStrindex(1) // "mykey"
	kvu.Value().SetStr("myval")
	attrIdx := int32(dict.AttributeTable().Len() - 1)

	cfg := defaultCfg()
	dest := pcommon.NewMap()
	profileIndices := pcommon.NewInt32Slice()
	profileIndices.Append(attrIdx)
	resolveAttributes(profileIndices, pcommon.NewInt32Slice(), dict, cfg, dest)

	val, ok := dest.Get("mykey")
	require.True(t, ok)
	assert.Equal(t, "myval", val.Str())
}
func TestResolveAttributes_UnitAnnotation(t *testing.T) {
	dict := buildDictWithStrings("cpu", "nanoseconds")
	dict.AttributeTable().AppendEmpty() // sentinel
	kvu := dict.AttributeTable().AppendEmpty()
	kvu.SetKeyStrindex(1)      // "cpu"
	kvu.Value().SetStr("high") // dummy value
	kvu.SetUnitStrindex(2)     // "nanoseconds"
	attrIdx := int32(dict.AttributeTable().Len() - 1)

	cfg := defaultCfg()
	dest := pcommon.NewMap()
	profileIndices := pcommon.NewInt32Slice()
	profileIndices.Append(attrIdx)
	resolveAttributes(profileIndices, pcommon.NewInt32Slice(), dict, cfg, dest)

	unitVal, ok := dest.Get("cpu#unit")
	require.True(t, ok)
	assert.Equal(t, "nanoseconds", unitVal.Str())
}

func TestResolveAttributes_SampleWinsOverProfile(t *testing.T) {
	dict := buildDictWithStrings("env", "production", "staging")
	dict.AttributeTable().AppendEmpty() // sentinel
	profileKVU := dict.AttributeTable().AppendEmpty()
	profileKVU.SetKeyStrindex(1)
	profileKVU.Value().SetStr("production")
	profileAttrIdx := int32(dict.AttributeTable().Len() - 1)

	sampleKVU := dict.AttributeTable().AppendEmpty()
	sampleKVU.SetKeyStrindex(1)
	sampleKVU.Value().SetStr("staging")
	sampleAttrIdx := int32(dict.AttributeTable().Len() - 1)

	cfg := defaultCfg()
	dest := pcommon.NewMap()
	profileIndices := pcommon.NewInt32Slice()
	profileIndices.Append(profileAttrIdx)
	sampleIndices := pcommon.NewInt32Slice()
	sampleIndices.Append(sampleAttrIdx)

	resolveAttributes(profileIndices, sampleIndices, dict, cfg, dest)

	val, ok := dest.Get("env")
	require.True(t, ok)
	assert.Equal(t, "staging", val.Str())
}

func TestResolveAttributes_CustomUnitSuffix(t *testing.T) {
	dict := buildDictWithStrings("latency", "ms")
	dict.AttributeTable().AppendEmpty()
	kvu := dict.AttributeTable().AppendEmpty()
	kvu.SetKeyStrindex(1)
	kvu.Value().SetInt(42)
	kvu.SetUnitStrindex(2)
	attrIdx := int32(dict.AttributeTable().Len() - 1)

	cfg := defaultCfg()
	cfg.UnitAttributeSuffix = "::unit"
	dest := pcommon.NewMap()
	profileIndices := pcommon.NewInt32Slice()
	profileIndices.Append(attrIdx)
	resolveAttributes(profileIndices, pcommon.NewInt32Slice(), dict, cfg, dest)

	_, ok := dest.Get("latency::unit")
	assert.True(t, ok)
}
