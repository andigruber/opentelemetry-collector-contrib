// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package profilestometricsconnector

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConfig_Validate_Defaults(t *testing.T) {
	cfg := &Config{
		TopN:                100,
		IncludeOtherBucket:  true,
		UnitAttributeSuffix: "#unit",
	}
	require.NoError(t, cfg.Validate())
}

func TestConfig_Validate_TopN_Zero(t *testing.T) {
	cfg := &Config{TopN: 0}
	err := cfg.Validate()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "top_n")
}

func TestConfig_Validate_TopN_Negative(t *testing.T) {
	cfg := &Config{TopN: -1}
	err := cfg.Validate()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "top_n")
}

func TestConfig_Validate_MaxStackDepth_Negative(t *testing.T) {
	cfg := &Config{TopN: 10, MaxStackDepth: -1}
	err := cfg.Validate()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "max_stack_depth")
}

func TestConfig_Validate_MaxStackDepth_Zero(t *testing.T) {
	cfg := &Config{TopN: 10, MaxStackDepth: 0}
	require.NoError(t, cfg.Validate())
}

func TestConfig_Validate_MinimalValid(t *testing.T) {
	cfg := &Config{TopN: 1}
	require.NoError(t, cfg.Validate())
}
