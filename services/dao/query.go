package dao

import (
	"context"

	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Query interface {
	AgentQuery
	APITokenQuery
	FRPClientQuery
	FRPServerQuery
	PlatformQuery
	FRPTrafficQuery
	CertQuery
	EndpointQuery
	LinkQuery
	NetworkQuery
	RouteEventQuery
	SystemSettingQuery
	UserQuery
	WireGuardQuery
	WorkerQuery
}

type Mutation interface {
	AgentMutation
	APITokenMutation
	FRPClientMutation
	FRPServerMutation
	FRPTrafficMutation
	CertMutation
	EndpointMutation
	LinkMutation
	NetworkMutation
	SystemSettingMutation
	UserMutation
	WireGuardMutation
	WorkerMutation
	UserGroupMutation
}

// queryImpl/mutationImpl 是具体表级实现的基础结构（持有 ctx）。
type queryImpl struct {
	ctx *app.Context
}

// db 是获取默认库 *gorm.DB 的便捷方法，供各子领域实现及测试直接使用。
func (q *queryImpl) db() *gorm.DB {
	return q.ctx.GetApp().GetDBManager().GetDefaultDB()
}

type mutationImpl struct {
	ctx *app.Context
}

// compositeQuery / compositeMutation 组合各子领域实现，对外暴露统一入口。
type compositeQuery struct {
	AgentQuery
	APITokenQuery
	FRPClientQuery
	FRPServerQuery
	PlatformQuery
	FRPTrafficQuery
	CertQuery
	EndpointQuery
	LinkQuery
	NetworkQuery
	RouteEventQuery
	SystemSettingQuery
	UserQuery
	WireGuardQuery
	WorkerQuery
}

type compositeMutation struct {
	AgentMutation
	APITokenMutation
	FRPClientMutation
	FRPServerMutation
	FRPTrafficMutation
	CertMutation
	EndpointMutation
	LinkMutation
	NetworkMutation
	SystemSettingMutation
	UserMutation
	WireGuardMutation
	WorkerMutation
	UserGroupMutation
}

func NewQuery(ctx *app.Context) Query {
	base := &queryImpl{ctx: ctx}
	query := &compositeQuery{
		FRPClientQuery:     newFRPClientQuery(base),
		FRPServerQuery:     newFRPServerQuery(base),
		AgentQuery:         newAgentQuery(base),
		APITokenQuery:      &apiTokenQuery{base},
		PlatformQuery:      &platformQuery{base},
		FRPTrafficQuery:    &frpTrafficQuery{base},
		CertQuery:          newCertQuery(base),
		EndpointQuery:      newEndpointQuery(base),
		LinkQuery:          newLinkQuery(base),
		NetworkQuery:       newNetworkQuery(base),
		RouteEventQuery:    newRouteEventQuery(base),
		SystemSettingQuery: &systemSettingQuery{base},
		UserQuery:          newUserQuery(base),
		WireGuardQuery:     newWireGuardQuery(base),
		WorkerQuery:        newWorkerQuery(base),
	}
	return query
}

func NewMutation(ctx *app.Context) Mutation {
	base := &mutationImpl{ctx: ctx}
	return &compositeMutation{
		FRPClientMutation:     newFRPClientMutation(base),
		FRPServerMutation:     newFRPServerMutation(base),
		AgentMutation:         newAgentMutation(base),
		APITokenMutation:      &apiTokenMutation{base},
		FRPTrafficMutation:    &frpTrafficMutation{base},
		CertMutation:          newCertMutation(base),
		EndpointMutation:      newEndpointMutation(base),
		LinkMutation:          newLinkMutation(base),
		NetworkMutation:       newNetworkMutation(base),
		SystemSettingMutation: &systemSettingMutation{base},
		UserMutation:          newUserMutation(base),
		WireGuardMutation:     newWireGuardMutation(base),
		WorkerMutation:        newWorkerMutation(base),
		UserGroupMutation:     newUserGroupMutation(base),
	}
}

var (
	_ Query    = (*compositeQuery)(nil)
	_ Mutation = (*compositeMutation)(nil)
)

// Gin 上下文会被复用，数据库操作使用原始请求上下文。
func requestDBContext(ctx *app.Context) context.Context {
	if request, ok := ctx.GetCtx().(*gin.Context); ok {
		return request.Request.Context()
	}
	return ctx.GetCtx()
}
