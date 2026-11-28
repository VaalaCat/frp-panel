package proxy_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	frpproxy "github.com/VaalaCat/frp-panel/biz/master/frp/client/proxy"
	"github.com/VaalaCat/frp-panel/internal/testutil/frptest"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/dao"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestWorkerIngressHandlersUseSharedProxyCRUD(t *testing.T) {
	for _, sendError := range []error{nil, errors.New("offline")} {
		t.Run(map[bool]string{true: "offline", false: "online"}[sendError != nil], func(t *testing.T) {
			stream := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 16), Err: sendError}
			ctx, owner := frptest.NewContext(t, stream)
			require.NoError(t, ctx.GetApp().GetDBManager().GetDefaultDB().AutoMigrate(&models.Worker{}))
			worker := &models.Worker{
				WorkerEntity: &models.WorkerEntity{ID: "worker", Name: "worker", Socket: models.JSON[*pb.Socket]{Data: &pb.Socket{Address: proto.String("unix-abstract:worker")}}},
				Agents:       []models.Agent{{AgentID: "a1"}},
			}
			require.NoError(t, dao.NewMutation(ctx).CreateWorkerForAgents(owner, worker))
			client := &models.FRPClient{FRPClientID: "client", Name: "worker-client", AgentID: proto.String("a1"),
				ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}
			require.NoError(t, dao.NewMutation(ctx).CreateFRPClient(owner, client))
			clientID := client.FRPClientID
			configJSON := []byte(`{"name":"worker-http","type":"http","customDomains":["api.example.test"],"subdomain":"api","locations":["/api"],"httpUser":"demo","httpPassword":"secret","hostHeaderRewrite":"worker.internal","requestHeaders":{"set":{"X-Source":"panel"}},"annotations":{"team":"tools","worker_id":"forged"},"plugin":{"type":"unix_domain_socket","unixPath":"@forged"}}`)
			created, err := frpproxy.CreateWorkerIngress(ctx, &pb.CreateWorkerIngressV2Request{WorkerId: worker.ID, FrpClientId: clientID, ExpectedVersion: 1, TypedConfigJson: configJSON})
			require.NoError(t, err)
			require.Equal(t, worker.ID, created.GetProxy().GetWorkerId())
			require.EqualValues(t, 2, created.GetVersion())
			frptest.RequireClientNotification(t, stream, "a1", clientID, 2)
			updated, err := frpproxy.UpdateFRPClientProxy(ctx, &pb.UpdateFRPClientProxyRequest{
				FrpClientId: clientID, FrpClientProxyId: created.GetProxy().GetFrpClientProxyId(), ExpectedVersion: 2, TypedConfigJson: bytes.ReplaceAll(configJSON, []byte("api.example.test"), []byte("updated.example.test")),
			})
			require.NoError(t, err)
			require.Equal(t, worker.ID, updated.GetProxy().GetWorkerId())
			var config v1.HTTPProxyConfig
			require.NoError(t, json.Unmarshal(updated.GetProxy().GetTypedConfigJson(), &config))
			require.Equal(t, "@worker", config.Plugin.ClientPluginOptions.(*v1.UnixDomainSocketPluginOptions).UnixPath)
			require.Equal(t, "tools", config.Annotations["team"])
			require.Equal(t, []string{"updated.example.test"}, config.CustomDomains)
			require.Equal(t, worker.ID, config.Annotations["worker_id"])
			if sendError == nil {
				frptest.RequireClientNotification(t, stream, "a1", clientID, 3)
			}
			fetched, err := frpproxy.GetFRPClientProxy(ctx, &pb.GetFRPClientProxyRequest{FrpClientId: clientID, FrpClientProxyId: created.GetProxy().GetFrpClientProxyId()})
			require.NoError(t, err)
			require.True(t, proto.Equal(updated.GetProxy(), fetched.GetProxy()))
			listed, err := frpproxy.ListWorkerIngresses(ctx, &pb.ListWorkerIngressesRequest{WorkerId: worker.ID})
			require.NoError(t, err)
			require.Len(t, listed.GetProxies(), 1)
			require.True(t, proto.Equal(updated.GetProxy(), listed.GetProxies()[0]))
			_, err = frpproxy.CreateWorkerIngress(ctx, &pb.CreateWorkerIngressV2Request{WorkerId: worker.ID, FrpClientId: clientID, ExpectedVersion: 1, TypedConfigJson: configJSON})
			require.Error(t, err)
			require.Empty(t, stream.Sent)
			_, err = frpproxy.CreateWorkerIngress(ctx, &pb.CreateWorkerIngressV2Request{WorkerId: worker.ID, FrpClientId: clientID, ExpectedVersion: 3, TypedConfigJson: []byte(`{"name":"bad","type":"http"}`)})
			require.Error(t, err)
			saved, err := dao.NewQuery(ctx).GetFRPClient(owner, clientID)
			require.NoError(t, err)
			require.EqualValues(t, 3, saved.Version)
			require.Empty(t, stream.Sent)
			deleted, err := frpproxy.DeleteFRPClientProxy(ctx, &pb.DeleteFRPClientProxyRequest{FrpClientId: clientID, FrpClientProxyId: created.GetProxy().GetFrpClientProxyId(), ExpectedVersion: 3})
			require.NoError(t, err)
			require.EqualValues(t, 4, deleted.GetVersion())
			if sendError == nil {
				frptest.RequireClientNotification(t, stream, "a1", clientID, 4)
			}
			listed, err = frpproxy.ListWorkerIngresses(ctx, &pb.ListWorkerIngressesRequest{WorkerId: worker.ID})
			require.NoError(t, err)
			require.Empty(t, listed.GetProxies())
		})
	}
}
