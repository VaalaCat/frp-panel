package user

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/cache/apitoken"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/google/uuid"
	"github.com/samber/lo"
)

type APITokenHandler struct {
	Cache *apitoken.APITokenCache
}

// CreateAPIToken 校验请求、生成并保存一枚长期加入令牌。
func CreateAPIToken(ctx *app.Context, req *pb.CreateAPITokenRequest) (*pb.CreateAPITokenResponse, error) {
	// 1. 校验用途和可选到期时间。
	name := strings.TrimSpace(req.GetName())
	if name == "" {
		return nil, errors.New("API token name is required")
	}
	var expiresAt *time.Time
	if req.ExpiresAtMs != nil {
		expiresAt = lo.ToPtr(time.UnixMilli(req.GetExpiresAtMs()))
		if !expiresAt.After(time.Now()) {
			return nil, errors.New("API token expiration must be in the future")
		}
	}

	// 2. 生成明文，随固定加入权限保存哈希。
	var random [32]byte
	rand.Read(random[:])
	plaintext := apitoken.APITokenPrefix + base64.RawURLEncoding.EncodeToString(random[:])
	token := &models.APIToken{
		ID:        uuid.NewString(),
		Name:      name,
		TokenHash: apitoken.HashAPIToken(plaintext),
		ExpiresAt: expiresAt,
		Permissions: []defs.APIPermission{{
			Method: http.MethodPost,
			Path:   "^/api/v2/agent/create$",
		}},
	}
	if err := dao.NewMutation(ctx).CreateAPIToken(common.GetUserInfo(ctx), token); err != nil {
		return nil, err
	}

	// 3. 仅创建响应返回明文。
	return &pb.CreateAPITokenResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS},
		Token:  plaintext,
	}, nil
}

// ListAPITokens 查询当前账户的令牌并返回列表字段。
func ListAPITokens(ctx *app.Context, _ *pb.ListAPITokensRequest) (*pb.ListAPITokensResponse, error) {
	// 1. 读取当前账户创建的令牌。
	tokens, err := dao.NewQuery(ctx).ListAPITokens(common.GetUserInfo(ctx))
	if err != nil {
		return nil, err
	}

	// 2. 转成不含哈希或明文的列表项。
	return &pb.ListAPITokensResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS},
		Tokens: lo.Map(tokens, func(token models.APIToken, _ int) *pb.APITokenInfo {
			return &pb.APITokenInfo{
				Id:   token.ID,
				Name: token.Name,
				Permissions: lo.Map(token.Permissions, func(permission defs.APIPermission, _ int) *pb.APIPermission {
					return &pb.APIPermission{
						Method: &permission.Method,
						Path:   &permission.Path,
					}
				}),
				CreatedAtMs:  token.CreatedAt.UnixMilli(),
				ExpiresAtMs:  apiTokenTimeMillis(token.ExpiresAt),
				RevokedAtMs:  apiTokenTimeMillis(token.RevokedAt),
				LastUsedAtMs: apiTokenTimeMillis(token.LastUsedAt),
			}
		}),
	}, nil
}

// RevokeAPIToken 撤销当前账户的令牌并移除缓存。
func (h APITokenHandler) RevokeAPIToken(ctx *app.Context, req *pb.RevokeAPITokenRequest) (*pb.RevokeAPITokenResponse, error) {
	// 1. 落库撤销令牌并清除缓存。
	if err := h.Cache.Revoke(ctx, common.GetUserInfo(ctx), req.GetId(), time.Now()); err != nil {
		return nil, err
	}
	return &pb.RevokeAPITokenResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}}, nil
}

func apiTokenTimeMillis(at *time.Time) *int64 {
	if at == nil {
		return nil
	}
	return lo.ToPtr(at.UnixMilli())
}
