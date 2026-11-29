package dao

import (
	"context"
	"encoding/json"

	"github.com/VaalaCat/frp-panel/models"
	"gorm.io/gorm/clause"
)

const clientIPHeadersSettingKey = "client_ip_headers"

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

// GetRuntimeConfig 读取并解码来源 IP 请求头设置。
func (q *systemSettingQuery) GetRuntimeConfig(ctx context.Context) (models.RuntimeConfig, error) {
	// 1. 按设置键读取对应行，缺少设置时使用零值。
	var row models.SystemSetting
	result := q.db().WithContext(ctx).Where(&models.SystemSetting{Key: clientIPHeadersSettingKey}).Find(&row)
	if result.Error != nil || result.RowsAffected == 0 {
		return models.RuntimeConfig{}, result.Error
	}

	// 2. 解码请求头列表，失败时记录警告并使用零值。
	var headers []string
	if err := json.Unmarshal([]byte(row.Value), &headers); err != nil {
		q.ctx.Logger().WithError(err).WithField("key", clientIPHeadersSettingKey).Warn("cannot decode system setting")
		return models.RuntimeConfig{}, nil
	}
	return models.RuntimeConfig{ClientIPHeaders: headers}, nil
}

// SaveRuntimeConfig 编码并保存来源 IP 请求头设置。
func (m *systemSettingMutation) SaveRuntimeConfig(ctx context.Context, cfg models.RuntimeConfig) error {
	// 1. 将请求头列表编码为 JSON。
	value, err := json.Marshal(cfg.ClientIPHeaders)
	if err != nil {
		return err
	}

	// 2. 插入或更新这一条设置。
	row := models.SystemSetting{Key: clientIPHeadersSettingKey, Value: string(value)}
	return m.ctx.GetApp().GetDBManager().GetDefaultDB().WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
	}).Create(&row).Error
}
