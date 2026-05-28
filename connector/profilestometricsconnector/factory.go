// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package profilestometricsconnector // import "github.com/open-telemetry/opentelemetry-collector-contrib/connector/profilestometricsconnector"

import (
	"context"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/connector"
	"go.opentelemetry.io/collector/connector/xconnector"
	"go.opentelemetry.io/collector/consumer"

	"github.com/open-telemetry/opentelemetry-collector-contrib/connector/profilestometricsconnector/internal/metadata"
)

// NewFactory returns a connector.Factory.
func NewFactory() xconnector.Factory {
	return xconnector.NewFactory(
		metadata.Type,
		createDefaultConfig,
		xconnector.WithProfilesToMetrics(createProfilesToMetrics, metadata.ProfilesToMetricsStability),
	)
}

func createDefaultConfig() component.Config {
	return &Config{
		TopN:                100,
		IncludeOtherBucket:  true,
		UnitAttributeSuffix: "#unit",
	}
}

func createProfilesToMetrics(
	_ context.Context,
	_ connector.Settings,
	cfg component.Config,
	nextConsumer consumer.Metrics,
) (xconnector.Profiles, error) {
	c := cfg.(*Config)
	return &profilesToMetricsConnector{
		cfg:      c,
		consumer: nextConsumer,
	}, nil
}
