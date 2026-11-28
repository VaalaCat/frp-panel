package wg

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/utils"
	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

const maxAutoAddressCreateAttempts = 3

func createWireGuardWithAddress(ctx *app.Context, userInfo models.UserInfo, wg *models.WireGuard, desired string) (err error) {
	if wg == nil {
		return fmt.Errorf("invalid wireguard entity")
	}
	if wg.WireGuardEntity == nil {
		wg.Model = gorm.Model{}
		return fmt.Errorf("invalid wireguard entity")
	}
	succeeded := false
	defer func() {
		if !succeeded {
			clearFailedWireGuardCreateState(wg)
		}
	}()
	auto := desired == ""
	attempts := 1
	if auto {
		attempts = maxAutoAddressCreateAttempts
	}

	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		wg.Model = gorm.Model{}
		wg.LocalAddress = ""
		err := createWireGuardAddressAttempt(ctx, userInfo, wg, desired)
		if err == nil {
			succeeded = true
			return nil
		}
		lastErr = err
		if isDisplayNameUniqueConflict(err) {
			return loadDisplayNameConflict(ctx, userInfo, wg)
		}
		if isLocalAddressUniqueConflict(err) {
			if !auto {
				return fmt.Errorf("address already in use in network")
			}
		} else if !(auto && isSQLiteDatabaseLocked(err)) {
			return err
		}
		if attempt+1 < attempts {
			time.Sleep(time.Duration(attempt+1) * 10 * time.Millisecond)
		}
	}
	return lastErr
}

func clearFailedWireGuardCreateState(wg *models.WireGuard) {
	wg.Model = gorm.Model{}
	wg.LocalAddress = ""
}

func createWireGuardAddressAttempt(ctx *app.Context, userInfo models.UserInfo, wg *models.WireGuard, desired string) error {
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	return db.Transaction(func(tx *gorm.DB) error {
		var network models.Network
		if err := tx.Where("id = ? AND user_id = ? AND tenant_id = ?", wg.NetworkID, userInfo.GetUserID(), userInfo.GetTenantID()).First(&network).Error; err != nil {
			return fmt.Errorf("load network %d: %w", wg.NetworkID, err)
		}
		var used []string
		if err := tx.Model(&models.WireGuard{}).
			Where("network_id = ? AND user_id = ? AND tenant_id = ?", wg.NetworkID, userInfo.GetUserID(), userInfo.GetTenantID()).
			Pluck("local_address", &used).Error; err != nil {
			return fmt.Errorf("list used addresses: %w", err)
		}
		address, err := allocateAddress(network.CIDR, used, desired)
		if err != nil {
			return err
		}
		wg.UserId = uint32(userInfo.GetUserID())
		wg.TenantId = uint32(userInfo.GetTenantID())
		wg.LocalAddress = address
		if err := dao.PrepareWireGuardPorts(tx, wg); err != nil {
			return err
		}
		return tx.Omit("AdvertisedEndpoints").Create(wg).Error
	})
}

func allocateAddress(cidr string, used []string, desired string) (string, error) {
	normalizedDesired := ""
	if desired != "" {
		addr, _, err := models.ParseIPOrCIDRWithNetip(desired)
		if err != nil {
			return "", fmt.Errorf("invalid address %q: %w", desired, err)
		}
		normalizedDesired = addr.String()
		inRange, err := utils.IsIPFree(cidr, nil, normalizedDesired)
		if err != nil {
			return "", err
		}
		if !inRange {
			return "", fmt.Errorf("address out of range in network %s", cidr)
		}
		free, err := utils.IsIPFree(cidr, used, normalizedDesired)
		if err != nil {
			return "", err
		}
		if !free {
			return "", fmt.Errorf("address already in use in network %s", cidr)
		}
	}
	allocated, err := utils.AllocateIP(cidr, used, normalizedDesired)
	if err != nil {
		return "", fmt.Errorf("allocate address in %s (network may be exhausted): %w", cidr, err)
	}
	prefix, err := netip.ParsePrefix(cidr)
	if err != nil {
		return "", err
	}
	addr, _, err := models.ParseIPOrCIDRWithNetip(allocated)
	if err != nil {
		return "", err
	}
	return netip.PrefixFrom(addr, prefix.Bits()).String(), nil
}

func loadDisplayNameConflict(ctx *app.Context, userInfo models.UserInfo, wg *models.WireGuard) error {
	var network models.Network
	err := ctx.GetApp().GetDBManager().GetDefaultDB().
		Where("id = ? AND user_id = ? AND tenant_id = ?", wg.NetworkID, userInfo.GetUserID(), userInfo.GetTenantID()).
		First(&network).Error
	if err != nil {
		return fmt.Errorf("load network %d for display name conflict: %w", wg.NetworkID, err)
	}
	return displayNameConflictError(network.Name, wg.DisplayName)
}

func isDisplayNameUniqueConflict(err error) bool {
	return isNamedUniqueConflict(err, "idx_network_display_name", "wireguards.network_id, wireguards.display_name", "network_id,display_name")
}

func isLocalAddressUniqueConflict(err error) bool {
	return isNamedUniqueConflict(err, "idx_network_local_address", "wireguards.network_id, wireguards.local_address", "network_id,local_address")
}

func isNamedUniqueConflict(err error, indexName, sqliteColumns, columnPair string) bool {
	unique, details := uniqueConstraintDetails(err)
	if !unique {
		return false
	}
	message := strings.ToLower(strings.ReplaceAll(details, " ", ""))
	return strings.Contains(message, strings.ToLower(indexName)) ||
		strings.Contains(message, strings.ToLower(strings.ReplaceAll(sqliteColumns, " ", ""))) ||
		strings.Contains(message, strings.ToLower(columnPair))
}

type sqliteErrorCode interface {
	Code() int
}

type sqlStateError interface {
	SQLState() string
}

func uniqueConstraintDetails(err error) (bool, string) {
	if err == nil {
		return false, ""
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		if pgErr.Code != "23505" {
			return false, ""
		}
		return true, pgErr.ConstraintName + " " + pgErr.Detail
	}
	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) {
		if mysqlErr.Number != 1062 {
			return false, ""
		}
		return true, mysqlErr.Message
	}
	var sqliteErr sqliteErrorCode
	if errors.As(err, &sqliteErr) {
		code := sqliteErr.Code()
		if code != 2067 && code != 1555 {
			return false, ""
		}
		return true, err.Error()
	}
	var stateErr sqlStateError
	if errors.As(err, &stateErr) {
		if stateErr.SQLState() != "23505" {
			return false, ""
		}
		return true, err.Error()
	}
	message := strings.ToLower(err.Error())
	if !strings.Contains(message, "unique constraint failed:") {
		return false, ""
	}
	return true, message
}

func isSQLiteDatabaseLocked(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "database is locked") || strings.Contains(message, "database table is locked") || strings.Contains(message, "sqlite_busy")
}
