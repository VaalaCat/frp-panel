package dao

import (
	"context"
	"encoding/json"

	"github.com/VaalaCat/frp-panel/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	clientIPHeadersSettingKey = "client_ip_headers"
	agentReleaseTagSettingKey = "agent_release_tag"
	geoIPDBURLSettingKey      = "geoip_db_url"
)

// SystemSettingQuery 读取系统设置。
type SystemSettingQuery interface {
	// GetRuntimeConfig 加载运行时配置。
	GetRuntimeConfig(ctx context.Context) (cfg models.RuntimeConfig, err error)
}

// SystemSettingMutation 写入系统设置。
type SystemSettingMutation interface {
	// SaveRuntimeConfig 保存运行时配置。
	SaveRuntimeConfig(ctx context.Context, cfg models.RuntimeConfig) (err error)
}

type systemSettingQuery struct{ *queryImpl }
type systemSettingMutation struct{ *mutationImpl }

// GetRuntimeConfig 读取并解码运行时设置。
func (q *systemSettingQuery) GetRuntimeConfig(ctx context.Context) (models.RuntimeConfig, error) {
	// 1. 一次查询读取已知设置。
	var rows []models.SystemSetting
	if err := q.db().WithContext(ctx).Where(clause.IN{
		Column: clause.Column{Name: "key"},
		Values: []any{clientIPHeadersSettingKey, agentReleaseTagSettingKey, geoIPDBURLSettingKey},
	}).Find(&rows).Error; err != nil {
		return models.RuntimeConfig{}, err
	}

	// 2. 独立解码每个设置，损坏的值使用零值。
	var cfg models.RuntimeConfig
	for _, row := range rows {
		var err error
		switch row.Key {
		case clientIPHeadersSettingKey:
			var headers []string
			if err = json.Unmarshal([]byte(row.Value), &headers); err == nil {
				cfg.ClientIPHeaders = headers
			}
		case agentReleaseTagSettingKey:
			err = json.Unmarshal([]byte(row.Value), &cfg.AgentReleaseTag)
		case geoIPDBURLSettingKey:
			err = json.Unmarshal([]byte(row.Value), &cfg.GeoIPDBURL)
		}
		if err != nil {
			q.ctx.Logger().WithError(err).WithField("key", row.Key).Warn("cannot decode system setting")
		}
	}
	return cfg, nil
}

// SaveRuntimeConfig 编码并保存运行时设置。
func (m *systemSettingMutation) SaveRuntimeConfig(ctx context.Context, cfg models.RuntimeConfig) error {
	// 1. 将各项设置分别编码为 JSON。
	headers, err := json.Marshal(cfg.ClientIPHeaders)
	if err != nil {
		return err
	}
	tag, err := json.Marshal(cfg.AgentReleaseTag)
	if err != nil {
		return err
	}
	geoIPDBURL, err := json.Marshal(cfg.GeoIPDBURL)
	if err != nil {
		return err
	}

	// 2. 在同一个事务中插入或更新设置。
	rows := []models.SystemSetting{
		{Key: clientIPHeadersSettingKey, Value: string(headers)},
		{Key: agentReleaseTagSettingKey, Value: string(tag)},
		{Key: geoIPDBURLSettingKey, Value: string(geoIPDBURL)},
	}
	return m.ctx.GetApp().GetDBManager().GetDefaultDB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "key"}},
			DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
		}).Create(&rows).Error
	})
}
