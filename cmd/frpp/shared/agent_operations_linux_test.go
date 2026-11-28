//go:build linux

package shared

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

// 运维经过真实 Master HTTP 和 Agent 控制连接，只操作各 Agent 的临时目录。
func checkAgentOperations(t *testing.T, router http.Handler, token string, deniedTokens []string, agents [2]*pb.CreateAgentResponse, artifacts, binary string) {
	t.Helper()
	download := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/frpp" {
			http.ServeFile(w, r, binary)
			return
		}
		gz := gzip.NewWriter(w)
		_, _ = gz.Write([]byte("#!/bin/sh\necho workerd-acceptance\n"))
		_ = gz.Close()
	}))
	defer download.Close()
	for i, agent := range agents {
		id := agent.GetAgent().GetAgentId()
		status := &pb.GetAgentStatusResponse{}
		require.Equal(t, 200, freshRequest(t, router, token, "/api/v2/agent/status", &pb.GetAgentRequest{AgentId: id}, status))
		require.True(t, status.GetConnection().GetOnline())
		require.NotEmpty(t, status.GetVersion().GetGoVersion())
		require.NotEmpty(t, status.GetRemoteAddress())
		require.Positive(t, status.GetConnectedAtMs())
		install := &pb.InstallAgentWorkerdRequest{AgentId: id, DownloadUrl: download.URL + "/workerd.gz"}
		upgrade := &pb.UpgradeAgentRequest{AgentIds: []string{id}, DownloadUrl: proto.String(download.URL + "/frpp"), TargetPath: proto.String(filepath.Join(artifacts, "upgrade-"+id, "frpp")), Workdir: proto.String(filepath.Join(artifacts, "upgrade-"+id, "plan")), RestartService: proto.Bool(false), UseGithubProxy: proto.Bool(false)}
		for _, denied := range deniedTokens {
			for path, req := range map[string]proto.Message{"/api/v2/agent/install_workerd": install, "/api/v2/agent/upgrade": upgrade, "/api/v2/agent/status": &pb.GetAgentRequest{AgentId: id}} {
				code, err := sendFreshRequest(router, denied, path, req, &pb.CommonResponse{})
				require.NoError(t, err)
				require.NotEqual(t, 200, code)
			}
		}
		response := &pb.CommonResponse{}
		require.Equal(t, 200, freshRequest(t, router, token, "/api/v2/agent/install_workerd", install, response))
		require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, response.GetStatus().GetCode())
		installed := filepath.Join(artifacts, []string{"agent-0", "agent-1"}[i], "workerd")
		output, err := exec.Command(installed, "--version").CombinedOutput()
		require.NoError(t, err, "%s", output)
		require.Equal(t, "workerd-acceptance\n", string(output))
		require.NoError(t, os.MkdirAll(filepath.Dir(upgrade.GetTargetPath()), 0700))
		require.NoError(t, os.WriteFile(upgrade.GetTargetPath(), []byte("previous-binary"), 0755))
		require.Equal(t, 200, freshRequest(t, router, token, "/api/v2/agent/upgrade", upgrade, response))
		require.Equal(t, "accepted", response.GetStatus().GetMessage())
		expected, err := os.ReadFile(binary)
		require.NoError(t, err)
		require.Eventually(t, func() bool {
			actual, err := os.ReadFile(upgrade.GetTargetPath())
			return err == nil && bytes.Equal(expected, actual)
		}, 30*time.Second, 100*time.Millisecond)
		backup, err := os.ReadFile(upgrade.GetTargetPath() + ".bak")
		require.NoError(t, err)
		require.Equal(t, "previous-binary", string(backup))
		t.Logf("Agent %d: v2 workerd installation executed; remote upgrade replaced isolated binary with backup", i)
	}
}
