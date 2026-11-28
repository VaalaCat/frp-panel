package wg

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/VaalaCat/frp-panel/defs"
)

const maxWireGuardDisplayNameLength = 255

func normalizeWireGuardDisplayName(memberKind, agentID, requested string) (string, error) {
	displayName := strings.TrimSpace(requested)
	if displayName == "" {
		if memberKind == defs.WGMemberExternal {
			return "", fmt.Errorf("wireguard display name is required")
		}
		displayName = agentID
	}
	if utf8.RuneCountInString(displayName) > maxWireGuardDisplayNameLength {
		return "", fmt.Errorf("wireguard display name must not exceed %d characters", maxWireGuardDisplayNameLength)
	}
	return displayName, nil
}

func displayNameConflictError(networkName, displayName string) error {
	return fmt.Errorf("network %q already contains member %q", networkName, displayName)
}
