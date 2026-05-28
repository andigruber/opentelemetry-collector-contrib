// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package profilestologsconnector

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/connector"
	"go.opentelemetry.io/collector/connector/xconnector"
	"go.opentelemetry.io/collector/consumer/consumertest"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pprofile"

	"github.com/open-telemetry/opentelemetry-collector-contrib/connector/profilestologsconnector/internal/metadata"
)

func TestNewFactory(t *testing.T) {
	factory := NewFactory()
	assert.NotNil(t, factory)
	assert.Equal(t, component.MustNewType("profilestologs"), factory.Type())
}

func TestConnector_ConsumeProfiles(t *testing.T) {
	sink := &consumertest.LogsSink{}
	factory := NewFactory()
	cfg := factory.CreateDefaultConfig()

	settings := connector.Settings{ID: component.NewID(metadata.Type)}

	conn, err := factory.CreateProfilesToLogs(
		context.Background(),
		settings,
		cfg,
		sink,
	)
	require.NoError(t, err)
	require.NotNil(t, conn)

	profiles := pprofile.NewProfiles()
	rp := profiles.ResourceProfiles().AppendEmpty()
	rp.Resource().Attributes().PutStr("service.name", "test")
	sp := rp.ScopeProfiles().AppendEmpty()
	p := sp.Profiles().AppendEmpty()
	p.SetTime(pcommon.Timestamp(1000))
	s := p.Samples().AppendEmpty()
	s.Values().Append(1)

	err = conn.ConsumeProfiles(context.Background(), profiles)
	require.NoError(t, err)

	require.Equal(t, 1, len(sink.AllLogs()))
	logs := sink.AllLogs()[0]
	require.Equal(t, 1, logs.ResourceLogs().Len())
	rl := logs.ResourceLogs().At(0)
	svcName, ok := rl.Resource().Attributes().Get("service.name")
	require.True(t, ok)
	assert.Equal(t, "test", svcName.Str())
	require.Equal(t, 1, rl.ScopeLogs().Len())
	assert.Equal(t, 1, rl.ScopeLogs().At(0).LogRecords().Len())
}

func TestConnector_Capabilities(t *testing.T) {
	sink := &consumertest.LogsSink{}
	factory := NewFactory()
	conn, err := factory.CreateProfilesToLogs(
		context.Background(),
		connector.Settings{ID: component.NewID(metadata.Type)},
		factory.CreateDefaultConfig(),
		sink,
	)
	require.NoError(t, err)
	assert.False(t, conn.Capabilities().MutatesData)
}

func TestConnector_StartStop(t *testing.T) {
	sink := &consumertest.LogsSink{}
	factory := NewFactory()
	conn, err := factory.CreateProfilesToLogs(
		context.Background(),
		connector.Settings{ID: component.NewID(metadata.Type)},
		factory.CreateDefaultConfig(),
		sink,
	)
	require.NoError(t, err)

	require.NoError(t, conn.Start(context.Background(), nil))
	require.NoError(t, conn.Shutdown(context.Background()))
}

func TestFactory_ProfilesToLogsStability(t *testing.T) {
	factory := NewFactory().(xconnector.Factory)
	assert.Equal(t, component.StabilityLevelAlpha, factory.ProfilesToLogsStability())
}
