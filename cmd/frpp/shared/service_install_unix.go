//go:build !windows

package shared

import "os"

// protectAgentEnvFile 将新建或复用的凭据文件限制为当前所有者读写。
func protectAgentEnvFile(path string) error { return os.Chmod(path, 0600) }
