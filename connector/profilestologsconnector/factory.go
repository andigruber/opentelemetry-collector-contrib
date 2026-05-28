// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package profilestologsconnector // import "github.com/open-telemetry/opentelemetry-collector-contrib/connector/profilestologsconnector"

import (
	"context"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/connector"
	"go.opentelemetry.io/collector/connector/xconnector"
	"go.opentelemetry.io/collector/consumer"

	"github.com/open-telemetry/opentelemetry-collector-contrib/connector/profilestologsconnector/internal/metadata"
)

// NewFactory returns a connector.Factory.
func NewFactory() xconnector.Factory {
	return xconnector.NewFactory(
		metadata.Type,
		createDefaultConfig,
		xconnector.WithProfilesToLogs(createProfilesToLogs, metadata.ProfilesToLogsStability),
	)
}

func createDefaultConfig() component.Config {
	return &Config{
		MappingStrategy:     MappingStrategyOnePerTimestamp,
		UnitAttributeSuffix: "#unit",
	}
}

func createProfilesToLogs(
	_ context.Context,
	_ connector.Settings,
	cfg component.Config,
	nextConsumer consumer.Logs,
) (xconnector.Profiles, error) {
	c := cfg.(*Config)
	return &profilesToLogsConnector{
		cfg:      c,
		consumer: nextConsumer,
	}, nil
}
