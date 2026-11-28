package dao

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
	frpnative "github.com/fatedier/frp/pkg/config"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

type ClientConversionPreview struct {
	SourceVersion int64
	TargetMode    models.FRPConfigMode
	Validation    frpconfig.ValidationResult
	Common        *v1.ClientCommonConfig
	Proxies       []models.FRPClientProxyConfig
	Visitors      []models.FRPClientVisitorConfig
	RawConfig     []byte
	ConfigFormat  pb.FRPConfigFormat
}

type ServerConversionPreview struct {
	SourceVersion int64
	TargetMode    models.FRPConfigMode
	Validation    frpconfig.ValidationResult
	Config        *v1.ServerConfig
	RawConfig     []byte
	ConfigFormat  pb.FRPConfigFormat
}

func (q *frpClientQueryImpl) PreviewFRPClientConfigConversion(userInfo models.UserInfo, clientID string, expectedVersion int64, targetMode models.FRPConfigMode) (*ClientConversionPreview, error) {
	if err := validateConfigConversionRequest(userInfo, clientID, expectedVersion, targetMode); err != nil {
		return nil, err
	}
	db := q.db().WithContext(requestDBContext(q.ctx))
	var preview *ClientConversionPreview
	err := db.Transaction(func(tx *gorm.DB) error {
		client, err := loadFRPClientForConversion(tx, userInfo, clientID, expectedVersion)
		if err != nil {
			return err
		}
		preview, err = buildClientConversionPreview(tx, client, targetMode)
		return err
	})
	if err != nil {
		return nil, err
	}
	return preview, nil
}

func (q *frpServerQueryImpl) PreviewFRPServerConfigConversion(userInfo models.UserInfo, serverID string, expectedVersion int64, targetMode models.FRPConfigMode) (*ServerConversionPreview, error) {
	if err := validateConfigConversionRequest(userInfo, serverID, expectedVersion, targetMode); err != nil {
		return nil, err
	}
	db := q.db().WithContext(requestDBContext(q.ctx))
	server, err := loadFRPServerForConversion(db, userInfo, serverID, expectedVersion)
	if err != nil {
		return nil, err
	}
	return buildServerConversionPreview(server, targetMode)
}

func (m *frpClientMutationImpl) ConvertFRPClientConfigMode(userInfo models.UserInfo, clientID string, expectedVersion int64, targetMode models.FRPConfigMode) (*models.FRPClient, error) {
	if err := validateConfigConversionRequest(userInfo, clientID, expectedVersion, targetMode); err != nil {
		return nil, err
	}
	db := m.ctx.GetApp().GetDBManager().GetDefaultDB().WithContext(requestDBContext(m.ctx))
	converted := &models.FRPClient{}
	err := db.Transaction(func(tx *gorm.DB) error {
		client, err := loadFRPClientForConversion(tx, userInfo, clientID, expectedVersion)
		if err != nil {
			return err
		}
		preview, err := buildClientConversionPreview(tx, client, targetMode)
		if err != nil {
			return err
		}
		if !preview.Validation.Valid {
			return fmt.Errorf("cannot convert frp client config: %s", strings.Join(preview.Validation.Errors, "; "))
		}

		updates := map[string]any{
			"config_mode":   targetMode,
			"config_format": pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
			"version":       expectedVersion + 1,
		}
		switch targetMode {
		case models.FRPConfigModeStructured:
			updates["raw_config"] = []byte(nil)
			updates["common_config"] = datatypes.NewJSONType(*preview.Common)
			if err := tx.Where("tenant_id = ? AND frp_client_id = ?", userInfo.GetTenantID(), clientID).Delete(&models.FRPClientProxy{}).Error; err != nil {
				return err
			}
			if err := tx.Where("tenant_id = ? AND frp_client_id = ?", userInfo.GetTenantID(), clientID).Delete(&models.FRPClientVisitor{}).Error; err != nil {
				return err
			}
			for _, config := range preview.Proxies {
				proxy := &models.FRPClientProxy{
					FRPClientProxyID: uuid.NewString(), TenantID: userInfo.GetTenantID(), FRPClientID: clientID,
					Name: config.Name(), ProxyType: config.Type(), TypedConfig: datatypes.NewJSONType(config),
				}
				if err := tx.Create(proxy).Error; err != nil {
					return err
				}
			}
			for _, config := range preview.Visitors {
				visitor := &models.FRPClientVisitor{
					FRPClientVisitorID: uuid.NewString(), TenantID: userInfo.GetTenantID(), FRPClientID: clientID,
					Name: config.Name(), VisitorType: config.Type(), TypedConfig: datatypes.NewJSONType(config),
				}
				if err := tx.Create(visitor).Error; err != nil {
					return err
				}
			}
		case models.FRPConfigModeRaw:
			updates["raw_config"] = preview.RawConfig
			updates["common_config"] = datatypes.NewJSONType(v1.ClientCommonConfig{})
			if err := tx.Where("tenant_id = ? AND frp_client_id = ?", userInfo.GetTenantID(), clientID).Delete(&models.FRPClientProxy{}).Error; err != nil {
				return err
			}
			if err := tx.Where("tenant_id = ? AND frp_client_id = ?", userInfo.GetTenantID(), clientID).Delete(&models.FRPClientVisitor{}).Error; err != nil {
				return err
			}
		}
		if err := updateFRPClientConversion(tx, userInfo, clientID, expectedVersion, updates); err != nil {
			return err
		}
		return tx.Where("tenant_id = ? AND owner_user_id = ? AND frp_client_id = ?", userInfo.GetTenantID(), userInfo.GetUserID(), clientID).First(converted).Error
	})
	if err != nil {
		return nil, err
	}
	return converted, nil
}

func (m *frpServerMutationImpl) ConvertFRPServerConfigMode(userInfo models.UserInfo, serverID string, expectedVersion int64, targetMode models.FRPConfigMode) (*models.FRPServer, error) {
	if err := validateConfigConversionRequest(userInfo, serverID, expectedVersion, targetMode); err != nil {
		return nil, err
	}
	db := m.ctx.GetApp().GetDBManager().GetDefaultDB().WithContext(requestDBContext(m.ctx))
	converted := &models.FRPServer{}
	err := db.Transaction(func(tx *gorm.DB) error {
		server, err := loadFRPServerForConversion(tx, userInfo, serverID, expectedVersion)
		if err != nil {
			return err
		}
		preview, err := buildServerConversionPreview(server, targetMode)
		if err != nil {
			return err
		}
		if !preview.Validation.Valid {
			return fmt.Errorf("cannot convert frp server config: %s", strings.Join(preview.Validation.Errors, "; "))
		}

		updates := map[string]any{
			"config_mode":   targetMode,
			"config_format": pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
			"version":       expectedVersion + 1,
		}
		switch targetMode {
		case models.FRPConfigModeStructured:
			updates["raw_config"] = []byte(nil)
			updates["server_config"] = datatypes.NewJSONType(*preview.Config)
		case models.FRPConfigModeRaw:
			updates["raw_config"] = preview.RawConfig
			updates["server_config"] = datatypes.NewJSONType(v1.ServerConfig{})
		}
		update := tx.Model(&models.FRPServer{}).
			Where("tenant_id = ? AND owner_user_id = ? AND frp_server_id = ? AND version = ?", userInfo.GetTenantID(), userInfo.GetUserID(), serverID, expectedVersion).
			Updates(updates)
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected == 0 {
			return classifyFRPServerConversionUpdate(tx, userInfo, serverID)
		}
		return tx.Where("tenant_id = ? AND owner_user_id = ? AND frp_server_id = ?", userInfo.GetTenantID(), userInfo.GetUserID(), serverID).First(converted).Error
	})
	if err != nil {
		return nil, err
	}
	return converted, nil
}

func buildClientConversionPreview(db *gorm.DB, client *models.FRPClient, targetMode models.FRPConfigMode) (*ClientConversionPreview, error) {
	if targetMode == models.FRPConfigModeRaw && client.FRPServerID != nil {
		return nil, fmt.Errorf("unlink the frp server before converting to raw config")
	}
	if client.ConfigMode == targetMode {
		return nil, fmt.Errorf("frp client already uses target config mode")
	}
	preview := &ClientConversionPreview{SourceVersion: client.Version, TargetMode: targetMode}
	switch targetMode {
	case models.FRPConfigModeStructured:
		if bytes.Contains(client.RawConfig, []byte("{{")) {
			return nil, fmt.Errorf("cannot convert node templates to typed client settings without rendering; original source retained")
		}
		config, validation := frpconfig.ParseClientRaw(client.RawConfig)
		preview.Validation = validation
		preview.ConfigFormat = pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON
		if !validation.Valid {
			return preview, nil
		}
		preview.Common = &config.Common
		for _, configurer := range config.Proxies {
			config, err := models.NewFRPClientProxyConfig(configurer)
			if err != nil {
				return nil, err
			}
			preview.Proxies = append(preview.Proxies, config)
		}
		for _, configurer := range config.Visitors {
			config, err := models.NewFRPClientVisitorConfig(configurer)
			if err != nil {
				return nil, err
			}
			preview.Visitors = append(preview.Visitors, config)
		}
		preview.Validation.Warnings = append(preview.Validation.Warnings, "raw comments and formatting are not preserved")
	case models.FRPConfigModeRaw:
		proxies := []*models.FRPClientProxy{}
		if err := db.Where("tenant_id = ? AND frp_client_id = ?", client.TenantID, client.FRPClientID).Find(&proxies).Error; err != nil {
			return nil, err
		}
		visitors := []*models.FRPClientVisitor{}
		if err := db.Where("tenant_id = ? AND frp_client_id = ?", client.TenantID, client.FRPClientID).Find(&visitors).Error; err != nil {
			return nil, err
		}
		for _, proxy := range proxies {
			if proxy.Stopped {
				return nil, fmt.Errorf("cannot convert stopped proxies to raw config; start or delete them first")
			}
			if proxy.WorkerID != nil && len(proxy.RawConfig) > 0 {
				proxy.WorkerTarget = &models.Worker{}
				if err := db.Select("id", "socket").Where("id = ? AND tenant_id = ? AND user_id = ?", *proxy.WorkerID, client.TenantID, client.OwnerUserID).First(proxy.WorkerTarget).Error; err != nil {
					return nil, err
				}
			}
		}
		config, sources, err := frpconfig.ClientSourcesFromModels(client, proxies, visitors, false)
		if err != nil {
			return nil, err
		}
		preview.RawConfig, err = frpconfig.BuildClientSourceJSON(config, sources)
		if err != nil {
			return nil, err
		}
		preview.ConfigFormat = pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON
		var native v1.ClientConfig
		if err := frpnative.LoadConfigure(preview.RawConfig, &native, true); err != nil {
			preview.Validation = frpconfig.ValidationResult{Valid: true, Warnings: []string{err.Error()}}
		} else {
			checked := frpconfig.ClientConfig{Common: native.ClientCommonConfig}
			for _, proxy := range native.Proxies {
				checked.Proxies = append(checked.Proxies, proxy.ProxyConfigurer)
			}
			for _, visitor := range native.Visitors {
				checked.Visitors = append(checked.Visitors, visitor.VisitorConfigurer)
			}
			preview.Validation = frpconfig.ValidateClient(checked)
		}

	}
	return preview, nil
}

func buildServerConversionPreview(server *models.FRPServer, targetMode models.FRPConfigMode) (*ServerConversionPreview, error) {
	if server.ConfigMode == targetMode {
		return nil, fmt.Errorf("frp server already uses target config mode")
	}
	preview := &ServerConversionPreview{SourceVersion: server.Version, TargetMode: targetMode, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON}
	switch targetMode {
	case models.FRPConfigModeStructured:
		config, validation := frpconfig.ParseServerRaw(server.RawConfig)
		preview.Validation = validation
		if validation.Valid {
			preview.Config = &config
			preview.Validation.Warnings = append(preview.Validation.Warnings, "raw comments and formatting are not preserved")
		}
	case models.FRPConfigModeRaw:
		config := server.ServerConfig.Data()
		preview.Config = &config
		preview.Validation = frpconfig.ValidateServer(config)
		raw, err := frpconfig.BuildServerJSON(config)
		if err != nil {
			return nil, err
		}
		preview.RawConfig = raw
	}
	return preview, nil
}

func loadFRPClientForConversion(db *gorm.DB, userInfo models.UserInfo, clientID string, expectedVersion int64) (*models.FRPClient, error) {
	client := &models.FRPClient{}
	if err := db.Where("tenant_id = ? AND owner_user_id = ? AND frp_client_id = ?", userInfo.GetTenantID(), userInfo.GetUserID(), clientID).First(client).Error; err != nil {
		return nil, err
	}
	if client.Version != expectedVersion {
		return nil, ErrFRPClientVersionConflict
	}
	return client, nil
}

func loadFRPServerForConversion(db *gorm.DB, userInfo models.UserInfo, serverID string, expectedVersion int64) (*models.FRPServer, error) {
	server := &models.FRPServer{}
	if err := db.Where("tenant_id = ? AND owner_user_id = ? AND frp_server_id = ?", userInfo.GetTenantID(), userInfo.GetUserID(), serverID).First(server).Error; err != nil {
		return nil, err
	}
	if server.Version != expectedVersion {
		return nil, ErrFRPServerVersionConflict
	}
	return server, nil
}

func updateFRPClientConversion(tx *gorm.DB, userInfo models.UserInfo, clientID string, expectedVersion int64, updates map[string]any) error {
	update := tx.Model(&models.FRPClient{}).
		Where("tenant_id = ? AND owner_user_id = ? AND frp_client_id = ? AND version = ?", userInfo.GetTenantID(), userInfo.GetUserID(), clientID, expectedVersion).
		Updates(updates)
	if update.Error != nil {
		return update.Error
	}
	if update.RowsAffected == 0 {
		client := &models.FRPClient{}
		if err := tx.Select("version").Where("tenant_id = ? AND owner_user_id = ? AND frp_client_id = ?", userInfo.GetTenantID(), userInfo.GetUserID(), clientID).First(client).Error; err != nil {
			return err
		}
		return ErrFRPClientVersionConflict
	}
	return nil
}

func classifyFRPServerConversionUpdate(tx *gorm.DB, userInfo models.UserInfo, serverID string) error {
	server := &models.FRPServer{}
	if err := tx.Select("version").Where("tenant_id = ? AND owner_user_id = ? AND frp_server_id = ?", userInfo.GetTenantID(), userInfo.GetUserID(), serverID).First(server).Error; err != nil {
		return err
	}
	return ErrFRPServerVersionConflict
}

func validateConfigConversionRequest(userInfo models.UserInfo, resourceID string, expectedVersion int64, targetMode models.FRPConfigMode) error {
	if userInfo == nil || !userInfo.Valid() || resourceID == "" || expectedVersion < 1 {
		return fmt.Errorf("invalid frp config conversion")
	}
	if targetMode != models.FRPConfigModeRaw && targetMode != models.FRPConfigModeStructured {
		return fmt.Errorf("invalid target frp config mode")
	}
	return nil
}
