// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package profilestologsconnector

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConfigValidate_ValidStrategies(t *testing.T) {
	for _, s := range []MappingStrategy{
		MappingStrategyOnePerTimestamp,
		MappingStrategyOnePerSample,
		MappingStrategyOnePerSampleWithTimestampsArray,
	} {
		cfg := &Config{MappingStrategy: s, UnitAttributeSuffix: "#unit"}
		assert.NoError(t, cfg.Validate(), "strategy=%s", s)
	}
}

func TestConfigValidate_InvalidStrategy(t *testing.T) {
	cfg := &Config{MappingStrategy: "bad_strategy", UnitAttributeSuffix: "#unit"}
	require.Error(t, cfg.Validate())
}

func TestConfigValidate_NegativeMaxRecords(t *testing.T) {
	cfg := &Config{
		MappingStrategy:      MappingStrategyOnePerTimestamp,
		MaxRecordsPerProfile: -1,
		UnitAttributeSuffix:  "#unit",
	}
	require.Error(t, cfg.Validate())
}

func TestDefaultConfig(t *testing.T) {
	cfg := createDefaultConfig().(*Config)
	assert.Equal(t, MappingStrategyOnePerTimestamp, cfg.MappingStrategy)
	assert.Equal(t, "#unit", cfg.UnitAttributeSuffix)
	assert.Equal(t, 0, cfg.MaxRecordsPerProfile)
	assert.False(t, cfg.IncludeStackFramesDetail)
}
