package proxy

import (
	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"slices"
	"strings"
)

// 数据库事务提交后按稳定顺序清理运行缓存，再通知节点拉取目标。
func notifyFRPServiceChanges(ctx *app.Context, changes []dao.FRPServiceChange) {
	slices.SortFunc(changes, func(a, b dao.FRPServiceChange) int { return strings.Compare(a.ClientID, b.ClientID) })
	cache := ctx.GetApp().GetFRPClientRuntimeCache()
	for _, change := range changes {
		if change.Deleted && cache != nil {
			unlock := cache.LockResource(change.ClientID)
			cache.Delete(change.AgentID, change.ClientID)
			unlock()
		}
		frpclient.NotifyFRPClientChanged(ctx, change.AgentID, change.ClientID, change.Version)
	}
}
