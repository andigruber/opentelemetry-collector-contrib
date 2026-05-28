// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package profilestologsconnector // import "github.com/open-telemetry/opentelemetry-collector-contrib/connector/profilestologsconnector"

import (
	"context"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pprofile"
)

type profilesToLogsConnector struct {
	cfg      *Config
	consumer consumer.Logs
	component.StartFunc
	component.ShutdownFunc
}

func (c *profilesToLogsConnector) Capabilities() consumer.Capabilities {
	return consumer.Capabilities{MutatesData: false}
}

func (c *profilesToLogsConnector) ConsumeProfiles(ctx context.Context, profiles pprofile.Profiles) error {
	logs := plog.NewLogs()
	dict := profiles.Dictionary()

	for i := 0; i < profiles.ResourceProfiles().Len(); i++ {
		rp := profiles.ResourceProfiles().At(i)
		rl := logs.ResourceLogs().AppendEmpty()
		rp.Resource().CopyTo(rl.Resource())
		rl.SetSchemaUrl(rp.SchemaUrl())

		for j := 0; j < rp.ScopeProfiles().Len(); j++ {
			sp := rp.ScopeProfiles().At(j)
			sl := rl.ScopeLogs().AppendEmpty()
			sp.Scope().CopyTo(sl.Scope())
			sl.SetSchemaUrl(sp.SchemaUrl())

			for k := 0; k < sp.Profiles().Len(); k++ {
				p := sp.Profiles().At(k)
				convertProfile(sl, p, dict, c.cfg)
			}
		}
	}

	return c.consumer.ConsumeLogs(ctx, logs)
}
