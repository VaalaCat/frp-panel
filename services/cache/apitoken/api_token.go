package apitoken

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/utils"
)

const APITokenPrefix = "frpp_"

type APITokenCache struct {
	tokens utils.SyncMap[string, models.APIToken]
}

// NewAPITokenCache 初始化进程内令牌缓存。
func NewAPITokenCache() *APITokenCache {
	// 1. 创建空令牌缓存。
	return &APITokenCache{}
}

// HashAPIToken 计算令牌的十六进制 SHA-256 哈希。
func HashAPIToken(plaintext string) string {
	// 1. 哈希完整明文并编码成十六进制。
	hash := sha256.Sum256([]byte(plaintext))
	return hex.EncodeToString(hash[:])
}

// Authenticate 查找令牌、校验有效期并更新最近使用时间。
func (c *APITokenCache) Authenticate(ctx *app.Context, plaintext string, now time.Time) (models.APIToken, error) {
	// 1. 按哈希读取缓存，未命中时读核心库。
	hash := HashAPIToken(plaintext)
	token, cached := c.tokens.Load(hash)
	if !cached {
		stored, err := dao.NewQuery(ctx).GetAPITokenByHash(hash)
		if err != nil {
			return models.APIToken{}, err
		}
		token = *stored
	}

	// 2. 删除已撤销或到期的缓存项并拒绝请求。
	if token.RevokedAt != nil || (token.ExpiresAt != nil && !now.Before(*token.ExpiresAt)) {
		c.tokens.Delete(hash)
		return models.APIToken{}, errors.New("API token is revoked or expired")
	}

	// 3. 至少间隔一分钟写入最近使用时间，写入失败时拒绝请求。
	updateLastUsed := token.LastUsedAt == nil || now.Sub(*token.LastUsedAt) >= time.Minute
	if updateLastUsed {
		if err := dao.NewMutation(ctx).TouchAPIToken(token.ID, now); err != nil {
			return models.APIToken{}, err
		}
		token.LastUsedAt = &now
	}
	if !cached || updateLastUsed {
		c.tokens.Store(hash, token)
	}
	return token, nil
}

// Revoke 落库撤销令牌，再移除缓存项。
func (c *APITokenCache) Revoke(ctx *app.Context, user models.UserInfo, id string, now time.Time) error {
	// 1. 写入数据库，再按哈希清除缓存。
	hash, err := dao.NewMutation(ctx).RevokeAPIToken(user, id, now)
	if err != nil {
		return err
	}
	c.tokens.Delete(hash)
	return nil
}
