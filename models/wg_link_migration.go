package models

import (
	"fmt"

	"gorm.io/gorm"
)

var wireGuardLinkDirectionColumns = []string{
	"user_id",
	"tenant_id",
	"network_id",
	"from_wire_guard_id",
	"to_wire_guard_id",
}

type duplicateWireGuardLinkDirection struct {
	UserID          uint32 `gorm:"column:user_id"`
	TenantID        uint32 `gorm:"column:tenant_id"`
	NetworkID       uint   `gorm:"column:network_id"`
	FromWireGuardID uint   `gorm:"column:from_wire_guard_id"`
	ToWireGuardID   uint   `gorm:"column:to_wire_guard_id"`
	Count           int64  `gorm:"column:duplicate_count"`
}

func validateWireGuardLinkDirectionUniqueness(db *gorm.DB) error {
	migrator := db.Migrator()
	if !migrator.HasTable(&WireGuardLink{}) {
		return nil
	}
	for _, column := range wireGuardLinkDirectionColumns {
		if !migrator.HasColumn(&WireGuardLink{}, column) {
			return nil
		}
	}

	var duplicate duplicateWireGuardLinkDirection
	err := db.Unscoped().Table((&WireGuardLink{}).TableName()).
		Select("user_id, tenant_id, network_id, from_wire_guard_id, to_wire_guard_id, COUNT(*) AS duplicate_count").
		Group("user_id, tenant_id, network_id, from_wire_guard_id, to_wire_guard_id").
		Having("COUNT(*) > ?", 1).
		Limit(1).
		Scan(&duplicate).Error
	if err != nil {
		return fmt.Errorf("validate wireguard link direction uniqueness: %w", err)
	}
	if duplicate.Count == 0 {
		return nil
	}

	return fmt.Errorf(
		"duplicate wireguard link direction prevents unique index migration: user_id=%d tenant_id=%d network_id=%d from_wire_guard_id=%d to_wire_guard_id=%d count=%d",
		duplicate.UserID,
		duplicate.TenantID,
		duplicate.NetworkID,
		duplicate.FromWireGuardID,
		duplicate.ToWireGuardID,
		duplicate.Count,
	)
}
