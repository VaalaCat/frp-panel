package client_test

import (
	"context"
	"testing"

	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	frpserver "github.com/VaalaCat/frp-panel/biz/master/frp/server"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/stretchr/testify/require"
)

func TestValidateFRPRawConfigDoesNotRequireSavedResource(t *testing.T) {
	ctx := app.NewContext(context.Background(), app.NewApp())

	client, err := frpclient.ValidateFRPClientRawConfig(ctx, &pb.ValidateFRPClientRawConfigRequest{RawConfig: []byte(`{"serverAddr":`)})
	require.NoError(t, err)
	require.False(t, client.Result.Valid)
	require.NotEmpty(t, client.Result.Errors)

	client, err = frpclient.ValidateFRPClientRawConfig(ctx, &pb.ValidateFRPClientRawConfigRequest{RawConfig: []byte(`{"serverAddr":"127.0.0.1","webServer":{"port":7400}}`)})
	require.NoError(t, err)
	require.True(t, client.Result.Valid)
	require.False(t, client.Result.AgentCompatible)

	server, err := frpserver.ValidateFRPServerRawConfig(ctx, &pb.ValidateFRPServerRawConfigRequest{RawConfig: []byte(`{"bindPort":`)})
	require.NoError(t, err)
	require.False(t, server.Result.Valid)
	require.NotEmpty(t, server.Result.Errors)

	server, err = frpserver.ValidateFRPServerRawConfig(ctx, &pb.ValidateFRPServerRawConfigRequest{RawConfig: []byte(`{"bindPort":7000}`)})
	require.NoError(t, err)
	require.True(t, server.Result.Valid)
	require.True(t, server.Result.AgentCompatible)

	server, err = frpserver.ValidateFRPServerRawConfig(ctx, &pb.ValidateFRPServerRawConfigRequest{RawConfig: []byte(`{"bindPort":70000,"futureOption":true}`)})
	require.NoError(t, err)
	require.NotEmpty(t, server.Result.BlockingErrors)
	require.NotEmpty(t, server.Result.Errors)
	server, err = frpserver.ValidateFRPServerRawConfig(ctx, &pb.ValidateFRPServerRawConfigRequest{RawConfig: []byte(`{"bindPort":7000,"futureOption":true}`)})
	require.NoError(t, err)
	require.Empty(t, server.Result.BlockingErrors)
	require.NotEmpty(t, server.Result.Errors)
}
