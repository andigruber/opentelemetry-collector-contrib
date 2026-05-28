// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package profilestometricsconnector // import "github.com/open-telemetry/opentelemetry-collector-contrib/connector/profilestometricsconnector"

import (
	"errors"
)

// Config holds configuration for the profilestometrics connector.
type Config struct {
	// TopN is the number of top stacks (by total value) to emit per sample type.
	// Default: 100. Must be >= 1.
	TopN int `mapstructure:"top_n"`

	// IncludeOtherBucket emits an additional "(other)" data point summing all
	// stacks outside the top N. Default: true.
	IncludeOtherBucket bool `mapstructure:"include_other_bucket"`

	// MaxStackDepth limits the number of frames kept per stack. Truncation
	// removes root frames, keeping leaf frames. 0 means unlimited.
	MaxStackDepth int `mapstructure:"max_stack_depth"`

	// IncludeProfileAttributes adds resolved profile-level and sample-level
	// attributes as metric data point attributes. Default: false.
	// WARNING: this can significantly increase cardinality.
	IncludeProfileAttributes bool `mapstructure:"include_profile_attributes"`

	// UnitAttributeSuffix is the suffix appended to attribute keys for unit
	// annotations on KeyValueAndUnit attributes (only relevant when
	// IncludeProfileAttributes is true). Default: "#unit".
	UnitAttributeSuffix string `mapstructure:"unit_attribute_suffix"`
}

// Validate validates the config.
func (c *Config) Validate() error {
	if c.TopN < 1 {
		return errors.New("top_n must be >= 1")
	}
	if c.MaxStackDepth < 0 {
		return errors.New("max_stack_depth must be >= 0")
	}
	return nil
}
