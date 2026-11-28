package models

import (
	"strings"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestFRPServerProtoRoundTrip(t *testing.T) {
	for _, agent := range []*string{nil, lo.ToPtr("agent")} {
		info := &pb.FRPServerInfo{FrpServerId: "instance", Name: "name", TenantId: 0, OwnerUserId: 1, AgentId: agent, RawConfig: []byte("# comment\r\n\x00"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED, Version: 3, ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW}
		timestamp := time.Now()
		record := (&FRPServer{CreatedAt: timestamp}).FromPB(info)
		out := record.ToPB()
		require.True(t, proto.Equal(info, out))
		require.Equal(t, timestamp, record.CreatedAt)

		info.RawConfig[0] = 'x'
		require.NotEqual(t, info.RawConfig, record.RawConfig)
		out.RawConfig[0] = 'y'
		require.NotEqual(t, out.RawConfig, record.RawConfig)
		if agent != nil {
			*info.AgentId = "changed"
			require.Equal(t, "agent", *record.AgentID)
			*out.AgentId = "out"
			require.Equal(t, "agent", *record.AgentID)
		}
	}
	require.NotPanics(t, func() { (&FRPServer{}).FromPB(nil) })
}

func TestFRPStructuredServerProtoRoundTrip(t *testing.T) {
	info := &pb.FRPServerInfo{
		FrpServerId: "instance", Name: "name", ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED,
		ServerConfigJson: []byte(`{"bindPort":7000}`), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
	}
	record := (&FRPServer{}).FromPB(info)
	require.Equal(t, 7000, record.ServerConfig.Data().BindPort)
	restored := (&FRPServer{}).FromPB(record.ToPB())
	require.Equal(t, record.ServerConfig.Data(), restored.ServerConfig.Data())
}

func TestFRPServerValidation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		id     string
		mode   FRPConfigMode
		format pb.FRPConfigFormat
		state  pb.FRPDesiredState
		valid  bool
	}{
		{"json running", "a", FRPConfigModeRaw, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, true},
		{"yaml stopped", "a", FRPConfigModeRaw, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_YAML, pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED, true},
		{"toml running", "a", FRPConfigModeRaw, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, true},
		{"missing id", "", FRPConfigModeRaw, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, false},
		{strings.Repeat("中", 256), "a", FRPConfigModeRaw, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, false},
		{" ", "a", FRPConfigModeRaw, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, false},
		{"unspecified mode", "a", "", pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, false},
		{"unspecified format", "a", FRPConfigModeRaw, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_UNSPECIFIED, pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, false},
		{"unknown format", "a", FRPConfigModeRaw, pb.FRPConfigFormat(99), pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, false},
		{"unspecified state", "a", FRPConfigModeRaw, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, pb.FRPDesiredState_FRP_DESIRED_STATE_UNSPECIFIED, false},
		{"unknown state", "a", FRPConfigModeRaw, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, pb.FRPDesiredState(99), false},
		{"structured json", "a", FRPConfigModeStructured, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED, true},
		{"structured toml", "a", FRPConfigModeStructured, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record := &FRPServer{FRPServerID: tc.id, Name: tc.name, ConfigMode: tc.mode, ConfigFormat: tc.format, DesiredState: tc.state}
			if tc.valid {
				require.NoError(t, record.Validate())
			} else {
				require.Error(t, record.Validate())
			}
		})
	}
	validMaxName := &FRPServer{FRPServerID: "a", Name: strings.Repeat("中", 255), ConfigMode: FRPConfigModeRaw, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}
	require.NoError(t, validMaxName.Validate())
	var missing *FRPServer
	require.Error(t, missing.Validate())
	require.Error(t, (&FRPServer{FRPServerID: "a", Name: "a", ConfigMode: FRPConfigModeStructured, RawConfig: []byte("{}"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}).Validate())
}

func TestRawPlatformAuthRequiresNode(t *testing.T) {
	server := &FRPServer{FRPServerID: "entry", Name: "香港入口", AgentID: lo.ToPtr("node"), ConfigMode: FRPConfigModeRaw, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, PlatformAuth: true}
	require.NoError(t, server.Validate())
	server.AgentID = nil
	require.Error(t, server.Validate())
}
