package dao

import (
	"fmt"
	"strconv"

	"github.com/VaalaCat/frp-panel/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type LinkQuery interface {
	ListWireGuardLinksByNetwork(userInfo models.UserInfo, networkID uint) ([]*models.WireGuardLink, error)
	GetWireGuardLinkByID(userInfo models.UserInfo, id uint) (*models.WireGuardLink, error)
	GetWireGuardLinkByWireGuardIDs(userInfo models.UserInfo, fromWireGuardID, toWireGuardID uint) (*models.WireGuardLink, error)
	ListWireGuardLinksWithFilters(userInfo models.UserInfo, page, pageSize int, networkID uint, keyword string) ([]*models.WireGuardLink, error)
	CountWireGuardLinksWithFilters(userInfo models.UserInfo, networkID uint, keyword string) (int64, error)
	AdminListWireGuardLinksWithNetworkIDs(networkIDs []uint) ([]*models.WireGuardLink, error)
}

type LinkMutation interface {
	CreateWireGuardLink(userInfo models.UserInfo, link *models.WireGuardLink) error
	CreateWireGuardLinks(userInfo models.UserInfo, links ...*models.WireGuardLink) error
	UpdateWireGuardLink(userInfo models.UserInfo, id uint, link *models.WireGuardLink) error
	DeleteWireGuardLink(userInfo models.UserInfo, id uint) error
	CreateWireGuardLinkPair(userInfo models.UserInfo, forward, reverse *models.WireGuardLink) error
	UpdateWireGuardLinkPair(userInfo models.UserInfo, forward, reverse *models.WireGuardLink) error
	DeleteWireGuardLinkPair(userInfo models.UserInfo, forwardID, reverseID uint) error
}

type linkQuery struct{ *queryImpl }
type linkMutation struct{ *mutationImpl }

func newLinkQuery(base *queryImpl) LinkQuery          { return &linkQuery{base} }
func newLinkMutation(base *mutationImpl) LinkMutation { return &linkMutation{base} }

func (m *linkMutation) CreateWireGuardLink(userInfo models.UserInfo, link *models.WireGuardLink) error {
	if link == nil {
		return fmt.Errorf("invalid wg link")
	}
	if link.WireGuardLinkEntity == nil {
		link.WireGuardLinkEntity = &models.WireGuardLinkEntity{}
	}
	link.UserId = uint32(userInfo.GetUserID())
	link.TenantId = uint32(userInfo.GetTenantID())
	db := m.ctx.GetApp().GetDBManager().GetDefaultDB()
	return db.Create(link).Error
}

func (m *linkMutation) CreateWireGuardLinks(userInfo models.UserInfo, links ...*models.WireGuardLink) error {
	if len(links) == 0 {
		return fmt.Errorf("invalid wg links")
	}
	for _, link := range links {
		link.UserId = uint32(userInfo.GetUserID())
		link.TenantId = uint32(userInfo.GetTenantID())
	}
	db := m.ctx.GetApp().GetDBManager().GetDefaultDB()
	return db.Create(links).Error
}

func (m *linkMutation) UpdateWireGuardLink(userInfo models.UserInfo, id uint, link *models.WireGuardLink) error {
	if id == 0 || link == nil {
		return fmt.Errorf("invalid wg link id or entity")
	}
	link.Model.ID = id
	if link.WireGuardLinkEntity == nil {
		link.WireGuardLinkEntity = &models.WireGuardLinkEntity{}
	}
	link.UserId = uint32(userInfo.GetUserID())
	link.TenantId = uint32(userInfo.GetTenantID())
	db := m.ctx.GetApp().GetDBManager().GetDefaultDB()
	return db.Where(&models.WireGuardLink{
		Model:               link.Model,
		WireGuardLinkEntity: &models.WireGuardLinkEntity{UserId: link.UserId, TenantId: link.TenantId},
	}).Omit("uuid").Save(link).Error
}

func (m *linkMutation) DeleteWireGuardLink(userInfo models.UserInfo, id uint) error {
	if id == 0 {
		return fmt.Errorf("invalid wg link id")
	}
	db := m.ctx.GetApp().GetDBManager().GetDefaultDB()
	return db.Unscoped().Where(&models.WireGuardLink{
		Model: gorm.Model{ID: id},
		WireGuardLinkEntity: &models.WireGuardLinkEntity{
			UserId:   uint32(userInfo.GetUserID()),
			TenantId: uint32(userInfo.GetTenantID()),
		}}).Delete(&models.WireGuardLink{}).Error
}

func (m *linkMutation) CreateWireGuardLinkPair(userInfo models.UserInfo, forward, reverse *models.WireGuardLink) error {
	if err := validateWireGuardLinkPair(forward, reverse, false); err != nil {
		return err
	}
	stampWireGuardLinkOwner(userInfo, forward, reverse)
	db := m.ctx.GetApp().GetDBManager().GetDefaultDB()
	return db.Transaction(func(tx *gorm.DB) error {
		for _, link := range []*models.WireGuardLink{forward, reverse} {
			result := tx.Omit(clause.Associations).Create(link)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return fmt.Errorf("create wireguard link pair row: affected %d rows", result.RowsAffected)
			}
		}
		return nil
	})
}

func (m *linkMutation) UpdateWireGuardLinkPair(userInfo models.UserInfo, forward, reverse *models.WireGuardLink) error {
	if err := validateWireGuardLinkPair(forward, reverse, true); err != nil {
		return err
	}
	stampWireGuardLinkOwner(userInfo, forward, reverse)
	db := m.ctx.GetApp().GetDBManager().GetDefaultDB()
	return db.Transaction(func(tx *gorm.DB) error {
		if err := requireOwnedWireGuardLinkPairRows(tx, userInfo, forward.ID, reverse.ID); err != nil {
			return err
		}
		for _, link := range []*models.WireGuardLink{forward, reverse} {
			result := tx.Model(&models.WireGuardLink{}).
				Where("id = ? AND user_id = ? AND tenant_id = ?", link.ID, link.UserId, link.TenantId).
				Updates(map[string]any{
					"to_endpoint_id":      link.ToEndpointID,
					"up_bandwidth_mbps":   link.UpBandwidthMbps,
					"down_bandwidth_mbps": link.DownBandwidthMbps,
					"latency_ms":          link.LatencyMs,
					"active":              link.Active,
					"dial_mode":           link.DialMode,
				})
			if result.Error != nil {
				return result.Error
			}
		}
		return nil
	})
}

func (m *linkMutation) DeleteWireGuardLinkPair(userInfo models.UserInfo, forwardID, reverseID uint) error {
	if forwardID == 0 || reverseID == 0 || forwardID == reverseID {
		return fmt.Errorf("invalid wg link pair ids")
	}
	db := m.ctx.GetApp().GetDBManager().GetDefaultDB()
	return db.Transaction(func(tx *gorm.DB) error {
		if err := requireOwnedWireGuardLinkPairRows(tx, userInfo, forwardID, reverseID); err != nil {
			return err
		}
		for _, id := range []uint{forwardID, reverseID} {
			result := tx.Unscoped().Where("id = ? AND user_id = ? AND tenant_id = ?", id, userInfo.GetUserID(), userInfo.GetTenantID()).
				Delete(&models.WireGuardLink{})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return fmt.Errorf("delete wireguard link %d: affected %d rows", id, result.RowsAffected)
			}
		}
		return nil
	})
}

func requireOwnedWireGuardLinkPairRows(tx *gorm.DB, userInfo models.UserInfo, forwardID, reverseID uint) error {
	var ownedIDs []uint
	err := tx.Model(&models.WireGuardLink{}).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ? AND tenant_id = ? AND id IN ?", userInfo.GetUserID(), userInfo.GetTenantID(), []uint{forwardID, reverseID}).
		Pluck("id", &ownedIDs).Error
	if err != nil {
		return fmt.Errorf("load owned wireguard link pair: %w", err)
	}

	var foundForward, foundReverse bool
	for _, id := range ownedIDs {
		foundForward = foundForward || id == forwardID
		foundReverse = foundReverse || id == reverseID
	}
	if !foundForward || !foundReverse {
		return fmt.Errorf("wireguard link pair rows are missing or not owned: forward_id=%d reverse_id=%d", forwardID, reverseID)
	}
	return nil
}

func validateWireGuardLinkPair(forward, reverse *models.WireGuardLink, requireIDs bool) error {
	if forward == nil || reverse == nil || forward.WireGuardLinkEntity == nil || reverse.WireGuardLinkEntity == nil {
		return fmt.Errorf("invalid wg link pair")
	}
	if forward.FromWireGuardID == 0 || forward.ToWireGuardID == 0 ||
		forward.FromWireGuardID != reverse.ToWireGuardID || forward.ToWireGuardID != reverse.FromWireGuardID ||
		forward.NetworkID == 0 || forward.NetworkID != reverse.NetworkID {
		return fmt.Errorf("invalid wg link pair endpoints")
	}
	if requireIDs && (forward.ID == 0 || reverse.ID == 0 || forward.ID == reverse.ID) {
		return fmt.Errorf("invalid wg link pair ids")
	}
	return nil
}

func stampWireGuardLinkOwner(userInfo models.UserInfo, links ...*models.WireGuardLink) {
	for _, link := range links {
		link.UserId = uint32(userInfo.GetUserID())
		link.TenantId = uint32(userInfo.GetTenantID())
	}
}

func (q *linkQuery) ListWireGuardLinksByNetwork(userInfo models.UserInfo, networkID uint) ([]*models.WireGuardLink, error) {
	if networkID == 0 {
		return nil, fmt.Errorf("invalid network id")
	}
	db := q.ctx.GetApp().GetDBManager().GetDefaultDB()
	var list []*models.WireGuardLink
	if err := preloadOwnedLinkAssociations(db, userInfo).Where(&models.WireGuardLink{
		WireGuardLinkEntity: &models.WireGuardLinkEntity{
			NetworkID: networkID,
			UserId:    uint32(userInfo.GetUserID()),
			TenantId:  uint32(userInfo.GetTenantID()),
		}}).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// GetWireGuardLinkByID 根据 ID 查询 Link（按租户隔离）
func (q *linkQuery) GetWireGuardLinkByID(userInfo models.UserInfo, id uint) (*models.WireGuardLink, error) {
	if id == 0 {
		return nil, fmt.Errorf("invalid wg link id")
	}
	db := q.ctx.GetApp().GetDBManager().GetDefaultDB()
	var m models.WireGuardLink
	if err := preloadOwnedLinkAssociations(db, userInfo).Where(&models.WireGuardLink{
		Model: gorm.Model{ID: id},
		WireGuardLinkEntity: &models.WireGuardLinkEntity{
			UserId:   uint32(userInfo.GetUserID()),
			TenantId: uint32(userInfo.GetTenantID()),
		},
	}).First(&m).Error; err != nil {
		return nil, err
	}
	return &m, nil
}

func (q *linkQuery) GetWireGuardLinkByWireGuardIDs(userInfo models.UserInfo, fromWireGuardID, toWireGuardID uint) (*models.WireGuardLink, error) {
	if fromWireGuardID == 0 || toWireGuardID == 0 {
		return nil, fmt.Errorf("invalid from wireguard id or to wireguard id")
	}
	db := q.ctx.GetApp().GetDBManager().GetDefaultDB()
	var link *models.WireGuardLink
	if err := preloadOwnedLinkAssociations(db, userInfo).Where(&models.WireGuardLink{WireGuardLinkEntity: &models.WireGuardLinkEntity{
		UserId:          uint32(userInfo.GetUserID()),
		TenantId:        uint32(userInfo.GetTenantID()),
		FromWireGuardID: fromWireGuardID,
		ToWireGuardID:   toWireGuardID,
	}}).First(&link).Error; err != nil {
		return nil, err
	}
	return link, nil
}

// ListWireGuardLinksWithFilters 分页查询 Link，支持按 networkID 过滤与关键字（数字时匹配 from/to id）
func (q *linkQuery) ListWireGuardLinksWithFilters(userInfo models.UserInfo, page, pageSize int, networkID uint, keyword string) ([]*models.WireGuardLink, error) {
	if page < 1 || pageSize < 1 {
		return nil, fmt.Errorf("invalid page or page size")
	}
	db := q.ctx.GetApp().GetDBManager().GetDefaultDB()
	var list []*models.WireGuardLink
	offset := (page - 1) * pageSize

	base := preloadOwnedLinkAssociations(applyLinkReadFilters(db.Model(&models.WireGuardLink{}), userInfo, networkID, keyword), userInfo)

	if err := base.Order("wireguard_links.id ASC").Offset(offset).Limit(pageSize).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// CountWireGuardLinksWithFilters 统计分页条件下的总数
func (q *linkQuery) CountWireGuardLinksWithFilters(userInfo models.UserInfo, networkID uint, keyword string) (int64, error) {
	db := q.ctx.GetApp().GetDBManager().GetDefaultDB()
	var count int64

	base := applyLinkReadFilters(db.Model(&models.WireGuardLink{}), userInfo, networkID, keyword)

	if err := base.Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

func preloadOwnedLinkAssociations(db *gorm.DB, userInfo models.UserInfo) *gorm.DB {
	ownedWG := ownedWireGuardAssociation(userInfo)
	return db.Preload("FromWireGuard", ownedWG).
		Preload("ToWireGuard", ownedWG).
		Preload("ToEndpoint", ownedEndpointAssociation(userInfo))
}

func applyLinkReadFilters(db *gorm.DB, userInfo models.UserInfo, networkID uint, keyword string) *gorm.DB {
	db = db.Where("wireguard_links.user_id = ? AND wireguard_links.tenant_id = ?", userInfo.GetUserID(), userInfo.GetTenantID())
	if networkID > 0 {
		db = db.Where("wireguard_links.network_id = ?", networkID)
	}
	if len(keyword) == 0 {
		return db
	}

	// behavior change: keyword matches readable endpoint names literally without widening link ownership.
	like := literalLikePattern(keyword)
	nameMatch := `EXISTS (
		SELECT 1 FROM wireguards
		WHERE wireguards.id IN (wireguard_links.from_wire_guard_id, wireguard_links.to_wire_guard_id)
			AND wireguards.user_id = wireguard_links.user_id
			AND wireguards.tenant_id = wireguard_links.tenant_id
			AND wireguards.deleted_at IS NULL
			AND wireguards.display_name LIKE ? ESCAPE '!'
	)`
	if v, err := strconv.ParseUint(keyword, 10, 64); err == nil {
		return db.Where("wireguard_links.from_wire_guard_id = ? OR wireguard_links.to_wire_guard_id = ? OR "+nameMatch, uint(v), uint(v), like)
	}
	return db.Where(nameMatch, like)
}

func (q *linkQuery) AdminListWireGuardLinksWithNetworkIDs(networkIDs []uint) ([]*models.WireGuardLink, error) {
	db := q.ctx.GetApp().GetDBManager().GetDefaultDB()
	var list []*models.WireGuardLink
	if err := db.Preload("ToEndpoint").
		Preload("FromWireGuard").Preload("ToWireGuard").
		Where("network_id IN ?", networkIDs).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}
