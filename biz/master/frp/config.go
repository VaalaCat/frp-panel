package frp

import (
	"fmt"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
)

// ConversionTargetMode validates and maps an API conversion target to its stored mode.
func ConversionTargetMode(mode pb.FRPConfigMode) (models.FRPConfigMode, error) {
	switch mode {
	case pb.FRPConfigMode_FRP_CONFIG_MODE_RAW:
		return models.FRPConfigModeRaw, nil
	case pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED:
		return models.FRPConfigModeStructured, nil
	default:
		return "", fmt.Errorf("invalid target frp config mode")
	}
}

// ValidationResultToPB maps shared FRP validation results to API responses.
func ValidationResultToPB(result frpconfig.ValidationResult) *pb.FRPConfigValidationResult {
	return &pb.FRPConfigValidationResult{
		Valid: result.Valid, AgentCompatible: result.AgentCompatible,
		Errors: result.Errors, Warnings: result.Warnings,
		BlockingErrors: result.BlockingErrors,
	}
}
