package dao

import (
	"time"

	"github.com/VaalaCat/frp-panel/models"
)

// APITokenQuery 查询核心库中的 API Token。
type APITokenQuery interface {
	// GetAPITokenByHash 按哈希读取令牌。
	GetAPITokenByHash(hash string) (*models.APIToken, error)
	// ListAPITokens 按创建时间倒序读取账户自己的令牌。
	ListAPITokens(user models.UserInfo) ([]models.APIToken, error)
}

// APITokenMutation 写入核心库中的 API Token。
type APITokenMutation interface {
	// TouchAPIToken 更新令牌的最近使用时间。
	TouchAPIToken(id string, usedAt time.Time) error
	// CreateAPIToken 保存账户自己的令牌。
	CreateAPIToken(user models.UserInfo, token *models.APIToken) error
	// RevokeAPIToken 撤销账户自己的令牌并返回其哈希。
	RevokeAPIToken(user models.UserInfo, id string, at time.Time) (hash string, err error)
}

type apiTokenQuery struct{ *queryImpl }
type apiTokenMutation struct{ *mutationImpl }

// GetAPITokenByHash 按哈希读取令牌。
func (q *apiTokenQuery) GetAPITokenByHash(hash string) (*models.APIToken, error) {
	// 1. 从核心库按哈希取一条记录。
	var token models.APIToken
	if err := q.db().WithContext(requestDBContext(q.ctx)).Take(&token, "token_hash = ?", hash).Error; err != nil {
		return nil, err
	}
	return &token, nil
}

// TouchAPIToken 更新令牌的最近使用时间。
func (m *apiTokenMutation) TouchAPIToken(id string, usedAt time.Time) error {
	// 1. 按令牌 ID 写入最近使用时间。
	return m.ctx.GetApp().GetDBManager().GetDefaultDB().WithContext(requestDBContext(m.ctx)).
		Model(&models.APIToken{}).Where("id = ?", id).Update("last_used_at", usedAt).Error
}

// ListAPITokens 按创建时间倒序读取账户自己的令牌。
func (q *apiTokenQuery) ListAPITokens(user models.UserInfo) ([]models.APIToken, error) {
	// 1. 按租户和用户过滤所有令牌，包括已撤销项。
	var tokens []models.APIToken
	err := q.db().WithContext(requestDBContext(q.ctx)).
		Where("tenant_id = ? AND owner_user_id = ?", user.GetTenantID(), user.GetUserID()).
		Order("created_at DESC").Find(&tokens).Error
	return tokens, err
}

// CreateAPIToken 保存账户自己的令牌。
func (m *apiTokenMutation) CreateAPIToken(user models.UserInfo, token *models.APIToken) error {
	// 1. 从登录账户填入租户和用户，再写核心库。
	token.TenantID = user.GetTenantID()
	token.OwnerUserID = user.GetUserID()
	return m.ctx.GetApp().GetDBManager().GetDefaultDB().WithContext(requestDBContext(m.ctx)).Create(token).Error
}

// RevokeAPIToken 撤销账户自己的令牌并返回其哈希。
func (m *apiTokenMutation) RevokeAPIToken(user models.UserInfo, id string, at time.Time) (string, error) {
	// 1. 查询属于当前租户和用户的令牌。
	db := m.ctx.GetApp().GetDBManager().GetDefaultDB().WithContext(requestDBContext(m.ctx))
	var token models.APIToken
	if err := db.Select("token_hash", "revoked_at").Take(&token,
		"id = ? AND tenant_id = ? AND owner_user_id = ?", id, user.GetTenantID(), user.GetUserID()).Error; err != nil {
		return "", err
	}

	// 2. 写入首次撤销时间，返回供缓存清除的哈希。
	if token.RevokedAt == nil {
		if err := db.Model(&models.APIToken{}).Where("id = ?", id).Update("revoked_at", at).Error; err != nil {
			return "", err
		}
	}
	return token.TokenHash, nil
}
