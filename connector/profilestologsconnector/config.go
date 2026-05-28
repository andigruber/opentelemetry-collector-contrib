// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package profilestologsconnector // import "github.com/open-telemetry/opentelemetry-collector-contrib/connector/profilestologsconnector"

import (
	"errors"
)

// MappingStrategy controls how a Sample explodes into log records.
type MappingStrategy string

const (
	// MappingStrategyOnePerTimestamp (default): emit one log record per timestamp.
	// If TimestampsUnixNano is empty, emit one record using Profile.Time.
	MappingStrategyOnePerTimestamp MappingStrategy = "one_per_timestamp"

	// MappingStrategyOnePerSample emits exactly one log record per Sample.
	MappingStrategyOnePerSample MappingStrategy = "one_per_sample"

	// MappingStrategyOnePerSampleWithTimestampsArray is an alias for MappingStrategyOnePerSample.
	MappingStrategyOnePerSampleWithTimestampsArray MappingStrategy = "one_per_sample_with_timestamps_array"
)

// Config holds configuration for the profilestologs connector.
type Config struct {
	// MappingStrategy controls how samples are mapped to log records.
	// Default: one_per_timestamp.
	MappingStrategy MappingStrategy `mapstructure:"mapping_strategy"`

	// MaxRecordsPerProfile is an optional cap on log records produced per input Profile.
	// 0 means no cap.
	MaxRecordsPerProfile int `mapstructure:"max_records_per_profile"`

	// IncludeStackFramesDetail enables per-frame detail attributes on each log record.
	IncludeStackFramesDetail bool `mapstructure:"include_stack_frames_detail"`

	// UnitAttributeSuffix is the suffix appended to attribute keys for unit annotations.
	// Default: "#unit".
	UnitAttributeSuffix string `mapstructure:"unit_attribute_suffix"`
}

// Validate validates the config.
func (c *Config) Validate() error {
	switch c.MappingStrategy {
	case MappingStrategyOnePerTimestamp, MappingStrategyOnePerSample, MappingStrategyOnePerSampleWithTimestampsArray:
		// valid
	default:
		return errors.New("mapping_strategy must be one of: one_per_timestamp, one_per_sample, one_per_sample_with_timestamps_array")
	}
	if c.MaxRecordsPerProfile < 0 {
		return errors.New("max_records_per_profile must be >= 0")
	}
	return nil
}
