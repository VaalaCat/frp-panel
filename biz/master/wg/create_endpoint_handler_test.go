package wg

import (
	"strings"
	"testing"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/stretchr/testify/require"
)

// Endpoint 创建前校验 Agent 存在且归属当前用户和租户，失败时不写入。
func TestCreateEndpoint_RequiresExistingOwnedAgent(t *testing.T) {
	t.Run("success/existing owned agent", func(t *testing.T) {
		ctx, userInfo := newPragmaOnTestCtx(t)
		if err := dao.NewMutation(ctx).CreateAgent(userInfo, &models.Agent{
			AgentID: "epc-owner", Secret: "s",
		}); err != nil {
			t.Fatalf("create backing agent: %v", err)
		}

		resp, err := CreateEndpoint(ctx, &pb.CreateEndpointRequest{Endpoint: &pb.Endpoint{
			Host: "epc-h1", Port: 51840, AgentId: "epc-owner",
		}})
		if err != nil {
			t.Fatalf("expected success creating endpoint for an existing owned agent, got: %v", err)
		}
		if resp.GetStatus().GetCode() != pb.RespCode_RESP_CODE_SUCCESS {
			t.Fatalf("expected success status, got %+v", resp.GetStatus())
		}

		count, err := dao.NewQuery(ctx).CountEndpointsWithFilters(userInfo, "epc-owner", 0, "")
		if err != nil || count != 1 {
			t.Fatalf("expected exactly one endpoint persisted: err=%v count=%d", err, count)
		}
	})

	t.Run("failure/nonexistent agent id", func(t *testing.T) {
		ctx, userInfo := newPragmaOnTestCtx(t)

		_, err := CreateEndpoint(ctx, &pb.CreateEndpointRequest{Endpoint: &pb.Endpoint{
			Host: "epc-h2", Port: 51841, AgentId: "epc-does-not-exist",
		}})
		if err == nil {
			t.Fatal("expected error creating endpoint for a nonexistent agent id")
		}
		if strings.Contains(err.Error(), "FOREIGN KEY constraint failed") {
			t.Fatalf("expected a readable ownership error, got raw FK error leaking through: %v", err)
		}

		// 用不带 agentID 过滤的 CountEndpoints 确认全库没有任何端点行——不能用
		// CountEndpointsWithFilters(带 agentID)校验,它自己也会因为这个 Agent 压根不存在而
		// 先报同一个 "record not found",不能反映"是否真的没插进去"。
		count, err := dao.NewQuery(ctx).CountEndpoints(userInfo)
		if err != nil || count != 0 {
			t.Fatalf("expected no endpoint to be persisted for a rejected create: err=%v count=%d", err, count)
		}
	})

	t.Run("boundary/empty agent id", func(t *testing.T) {
		ctx, _ := newPragmaOnTestCtx(t)

		_, err := CreateEndpoint(ctx, &pb.CreateEndpointRequest{Endpoint: &pb.Endpoint{
			Host: "epc-h3", Port: 51842, AgentId: "",
		}})
		if err == nil {
			t.Fatal("expected error creating endpoint with an empty agent id")
		}
		if strings.Contains(err.Error(), "FOREIGN KEY constraint failed") {
			t.Fatalf("expected a readable ownership error, got raw FK error leaking through: %v", err)
		}
	})

	for _, owner := range []*models.Agent{
		{AgentID: "other-user", OwnerUserID: 2, TenantID: 1, Secret: "s"},
		{AgentID: "other-tenant", OwnerUserID: 1, TenantID: 2, Secret: "s"},
	} {
		t.Run(owner.AgentID, func(t *testing.T) {
			ctx, _ := newPragmaOnTestCtx(t)
			db := ctx.GetApp().GetDBManager().GetDefaultDB()
			require.NoError(t, db.Create(owner).Error)
			_, err := CreateEndpoint(ctx, &pb.CreateEndpointRequest{Endpoint: &pb.Endpoint{
				AgentId: owner.AgentID, Host: "127.0.0.1", Port: 51820,
			}})
			require.Error(t, err)
		})
	}
}
