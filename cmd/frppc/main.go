package main

import (
	"os"

	"github.com/VaalaCat/frp-panel/cmd/frpp/shared"
	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/fatedier/golib/crypto"
	"github.com/spf13/cobra"
)

func main() {
	crypto.DefaultSalt = "frp"
	logger.InitLogger()
	cobra.MousetrapHelpText = ""

	cfg := conf.NewConfig()
	cmds := []*cobra.Command{
		shared.NewAgentCmd(cfg),
		shared.NewJoinCmd(cfg),
		shared.NewUpgradeCmd(cfg, defs.AgentServiceName),
		shared.NewUpgradeWorkerCmd(),
		shared.NewVersionCmd(),
	}
	rootCmd := shared.NewRootCmd(append(cmds, shared.NewServiceCommands("agent")...)...)

	shared.SetAgentCommandIfNonePresent(rootCmd)
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}
