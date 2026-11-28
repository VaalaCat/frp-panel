//go:build linux

package wg

import (
	"os"
	"path/filepath"
	"testing"
)

func fakeProc(t *testing.T, iface, v4val, v6all string) string {
	t.Helper()
	root := t.TempDir()
	v4dir := filepath.Join(root, "net/ipv4/conf", iface)
	v6dir := filepath.Join(root, "net/ipv6/conf/all")
	if err := os.MkdirAll(v4dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(v6dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if v4val != "" {
		os.WriteFile(filepath.Join(v4dir, "forwarding"), []byte(v4val), 0o644)
	}
	if v6all != "" {
		os.WriteFile(filepath.Join(v6dir, "forwarding"), []byte(v6all), 0o644)
	}
	return root
}

func TestEnableRelay_Success(t *testing.T) {
	root := fakeProc(t, "wg0", "0\n", "1\n")
	cap := enableAndDetectRelayCapability(root, "wg0")
	if !cap.IPv4Capable || !cap.IPv6Capable || cap.Reason != "" {
		t.Fatalf("unexpected cap: %+v", cap)
	}
	b, _ := os.ReadFile(filepath.Join(root, "net/ipv4/conf/wg0/forwarding"))
	if string(b) != "1" {
		t.Fatalf("forwarding not written, got %q", string(b))
	}
}

func TestEnableRelay_WriteDenied(t *testing.T) {
	root := fakeProc(t, "wg0", "0\n", "0\n")
	// 只读文件模拟写入被拒
	os.Chmod(filepath.Join(root, "net/ipv4/conf/wg0/forwarding"), 0o444)
	cap := enableAndDetectRelayCapability(root, "wg0")
	if cap.IPv4Capable {
		t.Fatalf("expect IPv4Capable=false on write denied")
	}
	if cap.Reason == "" {
		t.Fatalf("expect reason populated")
	}
	if cap.IPv6Capable {
		t.Fatalf("v6 all=0 must be IPv6Capable=false")
	}
}

func TestEnableRelay_MissingIfaceDir(t *testing.T) {
	root := fakeProc(t, "other0", "0\n", "0\n")
	cap := enableAndDetectRelayCapability(root, "wg0") // wg0 目录不存在
	if cap.IPv4Capable || cap.Reason == "" {
		t.Fatalf("expect failure with reason, got %+v", cap)
	}
}

func TestEnableRelay_AlreadyEnabled(t *testing.T) {
	root := fakeProc(t, "wg0", "1\n", "1\n")
	cap := enableAndDetectRelayCapability(root, "wg0")
	if !cap.IPv4Capable {
		t.Fatalf("already-enabled must be capable")
	}
}

func TestDisableInterfaceRedirects(t *testing.T) {
	root := fakeProc(t, "wg0", "1", "0")
	for _, iface := range []string{"wg0", "all"} {
		dir := filepath.Join(root, "net/ipv4/conf", iface)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, setting := range []string{"send_redirects", "accept_redirects"} {
			if err := os.WriteFile(filepath.Join(dir, setting), []byte("1"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := disableInterfaceRedirects(root, "wg0"); err != nil {
		t.Fatal(err)
	}
	for _, setting := range []string{"send_redirects", "accept_redirects"} {
		for iface, expected := range map[string]string{"wg0": "0", "all": "1"} {
			value, err := os.ReadFile(filepath.Join(root, "net/ipv4/conf", iface, setting))
			if err != nil || string(value) != expected {
				t.Fatalf("%s/%s: got %q, err %v", iface, setting, value, err)
			}
		}
	}
	if err := disableInterfaceRedirects(root, "missing0"); err == nil {
		t.Fatal("missing interface must report an error")
	}
}
