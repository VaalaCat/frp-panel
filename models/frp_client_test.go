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

func TestFRPClientProtoRoundTrip(t *testing.T) {
	for _, agent := range []*string{nil, lo.ToPtr("agent")} {
		info := &pb.FRPClientInfo{FrpClientId: "instance", Name: "name", TenantId: 0, OwnerUserId: 1, AgentId: agent, RawConfig: []byte("# comment\r\n\x00"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED, Version: 3, ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW}
		timestamp := time.Now()
		record := (&FRPClient{CreatedAt: timestamp}).FromPB(info)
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
	require.NotPanics(t, func() { (&FRPClient{}).FromPB(nil) })
}

func TestFRPStructuredClientProtoRoundTrip(t *testing.T) {
	info := &pb.FRPClientInfo{
		FrpClientId: "instance", Name: "name", ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED,
		CommonConfigJson: []byte(`{"serverAddr":"frps.example.test","serverPort":7000}`),
		ConfigFormat:     pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
	}
	record := (&FRPClient{}).FromPB(info)
	require.Equal(t, "frps.example.test", record.CommonConfig.Data().ServerAddr)
	restored := (&FRPClient{}).FromPB(record.ToPB())
	require.Equal(t, record.CommonConfig.Data(), restored.CommonConfig.Data())
}

func TestFRPClientValidation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mode   FRPConfigMode
		format pb.FRPConfigFormat
		state  pb.FRPDesiredState
		valid  bool
	}{
		{"a", FRPConfigModeRaw, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, true},
		{strings.Repeat("中", 255), FRPConfigModeRaw, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_YAML, pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED, true},
		{strings.Repeat("中", 256), FRPConfigModeRaw, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, false},
		{" ", FRPConfigModeRaw, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, false},
		{"a", "", pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, false},
		{"a", FRPConfigModeRaw, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_UNSPECIFIED, pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, false},
		{"a", FRPConfigModeRaw, pb.FRPConfigFormat(99), pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, false},
		{"a", FRPConfigModeRaw, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, pb.FRPDesiredState_FRP_DESIRED_STATE_UNSPECIFIED, false},
		{"a", FRPConfigModeStructured, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED, true},
		{"a", FRPConfigModeStructured, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED, false},
	} {
		record := &FRPClient{FRPClientID: "a", Name: tc.name, ConfigMode: tc.mode, ConfigFormat: tc.format, DesiredState: tc.state}
		if tc.valid {
			require.NoError(t, record.Validate())
		} else {
			require.Error(t, record.Validate())
		}
	}
	var missing *FRPClient
	require.Error(t, missing.Validate())
	require.Error(t, (&FRPClient{FRPClientID: "a", Name: "a", ConfigMode: FRPConfigModeStructured, RawConfig: []byte("{}"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}).Validate())
}
