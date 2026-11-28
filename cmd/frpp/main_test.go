package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const frppMainHelperEnv = "GO_WANT_FRPP_MAIN_HELPER"

func TestFrppMainExitCodes(t *testing.T) {
	tests := []struct {
		name        string
		args        []string
		wantFailure bool
		wantOutput  string
	}{
		{
			name:        "missing token exits nonzero",
			args:        []string{"dial", "client-id", "--target", "localhost:22"},
			wantFailure: true,
			wantOutput:  "token is required",
		},
		{
			name: "invalid API scheme exits nonzero",
			args: []string{
				"dial", "client-id",
				"--target", "localhost:22",
				"--token", "test-token",
				"--api", "ftp://master.example",
			},
			wantFailure: true,
			wantOutput:  "unsupported API URL scheme",
		},
		{name: "agent missing identity", args: []string{"agent"}, wantFailure: true, wantOutput: "agent id and secret are required"},
		{name: "agent invalid URL", args: []string{"agent", "--id", "agent", "--secret", "secret", "--api-url", "file:///tmp/cert"}, wantFailure: true, wantOutput: "invalid agent API URL"},
		{name: "agent help", args: []string{"agent", "--help"}, wantOutput: "Usage:"},
		{
			name:       "version exits zero",
			args:       []string{"version"},
			wantOutput: "Version",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestFrppMainSubprocess$", "--")
			cmd.Args = append(cmd.Args, tt.args...)
			cmd.Env = append(withoutEnvironmentVariable(os.Environ(), "FRPP_TOKEN"),
				frppMainHelperEnv+"=1",
				"FRPP_TOKEN=",
			)
			cmd.Dir = t.TempDir()
			cmd.Env = append(cmd.Env, "HOME="+cmd.Dir, "XDG_CONFIG_HOME="+cmd.Dir,
				"AGENT_ID=", "AGENT_SECRET=", "AGENT_API_URL=", "AGENT_RPC_URL=", "AGENT_STATE_FILE="+filepath.Join(cmd.Dir, "absent.json"))
			output, err := cmd.CombinedOutput()

			var exitErr *exec.ExitError
			exitedNonzero := errors.As(err, &exitErr) && exitErr.ExitCode() != 0
			if exitedNonzero != tt.wantFailure {
				t.Fatalf("frpp exit error = %v, output = %q, want failure = %v",
					err, output, tt.wantFailure)
			}
			if !strings.Contains(string(output), tt.wantOutput) {
				t.Fatalf("frpp output = %q, want %q", output, tt.wantOutput)
			}
			if tt.wantFailure && strings.Count(string(output), tt.wantOutput) != 1 {
				t.Fatalf("frpp output contains %q %d times, want once: %q",
					tt.wantOutput, strings.Count(string(output), tt.wantOutput), output)
			}
		})
	}
}

func TestFrppMainSubprocess(t *testing.T) {
	if os.Getenv(frppMainHelperEnv) != "1" {
		return
	}

	separator := -1
	for i, arg := range os.Args {
		if arg == "--" {
			separator = i
			break
		}
	}
	if separator == -1 {
		t.Fatal("missing subprocess argument separator")
	}
	os.Args = append([]string{"frpp"}, os.Args[separator+1:]...)
	main()
}

func withoutEnvironmentVariable(environment []string, name string) []string {
	prefix := name + "="
	filtered := make([]string, 0, len(environment))
	for _, item := range environment {
		if !strings.HasPrefix(item, prefix) {
			filtered = append(filtered, item)
		}
	}
	return filtered
}
