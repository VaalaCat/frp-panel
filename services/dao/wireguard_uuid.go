package dao

import (
	"fmt"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func (q *wireGuardQuery) GetWireGuardResourceIDByUUID(userInfo models.UserInfo, resourceTable, resourceUUID string) (uint32, error) {
	if !userInfo.Valid() {
		return 0, fmt.Errorf("invalid user")
	}
	switch resourceTable {
	case "networks", "wireguards", "endpoints", "wireguard_links":
	default:
		return 0, fmt.Errorf("invalid wireguard resource")
	}
	id, err := uuid.Parse(resourceUUID)
	if err != nil || id == uuid.Nil {
		// 格式不对的 UUID 不可能对应任何记录，和不存在同样处理。
		return 0, fmt.Errorf("invalid resource UUID: %w", gorm.ErrRecordNotFound)
	}
	var row struct{ ID uint32 }
	err = q.db().Table(resourceTable).Select("id").
		Where("uuid = ? AND user_id = ? AND tenant_id = ? AND deleted_at IS NULL", id.String(), userInfo.GetUserID(), userInfo.GetTenantID()).Take(&row).Error
	return row.ID, err
}
