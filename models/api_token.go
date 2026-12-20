package models

import (
	"time"

	"github.com/VaalaCat/frp-panel/defs"
)

type APIToken struct {
	ID          string `gorm:"size:36;primaryKey"`
	Name        string
	TenantID    int
	OwnerUserID int
	TokenHash   string               `gorm:"size:64;uniqueIndex;not null" json:"-"`
	Permissions []defs.APIPermission `gorm:"serializer:json"`
	CreatedAt   time.Time
	ExpiresAt   *time.Time
	RevokedAt   *time.Time
	LastUsedAt  *time.Time
}

// TableName 返回 API Token 的表名。
func (*APIToken) TableName() string {
	// 1. 使用核心库的 api_tokens 表。
	return "api_tokens"
}
