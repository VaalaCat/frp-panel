package main

import (
	"os"

	"github.com/VaalaCat/frp-panel/cmd/frpp/shared"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/VaalaCat/frp-panel/www"
	"github.com/fatedier/golib/crypto"
	"github.com/spf13/cobra"
)

func main() {
	crypto.DefaultSalt = "frp"
	logger.InitLogger()
	cobra.MousetrapHelpText = ""

	rootCmd := shared.BuildCommand(www.Assets)
	shared.SetMasterCommandIfNonePresent(rootCmd)
	if err := rootCmd.Execute(); err != nil {
		// behavior change: propagate Cobra failures to shells and ProxyCommand callers.
		os.Exit(1)
	}
}
