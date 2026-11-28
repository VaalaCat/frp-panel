//go:build !windows

package wg

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
)

func TestBuildAdvertisedRouteRules(t *testing.T) {
	t.Run("forward only", func(t *testing.T) {
		rules := buildAdvertisedRouteRules("wg0", "10.0.0.0/24", []string{"192.168.1.0/24"}, false)
		want := []advertisedRule{
			{table: "filter", chain: "FORWARD", spec: []string{"-i", "wg0", "-d", "192.168.1.0/24", "-j", "ACCEPT"}},
			{table: "filter", chain: "FORWARD", spec: []string{"-s", "192.168.1.0/24", "-o", "wg0", "-j", "ACCEPT"}},
		}
		if !reflect.DeepEqual(rules, want) {
			t.Fatalf("got %+v want %+v", rules, want)
		}
	})
	t.Run("with masquerade", func(t *testing.T) {
		rules := buildAdvertisedRouteRules("wg0", "10.0.0.0/24", []string{"192.168.1.0/24"}, true)
		if len(rules) != 3 {
			t.Fatalf("want 3 rules, got %d", len(rules))
		}
		nat := rules[2]
		wantSpec := []string{"-s", "10.0.0.0/24", "-d", "192.168.1.0/24", "!", "-o", "wg0", "-j", "MASQUERADE"}
		if nat.table != "nat" || nat.chain != "POSTROUTING" || !reflect.DeepEqual(nat.spec, wantSpec) {
			t.Fatalf("bad nat rule: %+v", nat)
		}
	})
	t.Run("multiple routes", func(t *testing.T) {
		rules := buildAdvertisedRouteRules("wg0", "10.0.0.0/24", []string{"192.168.1.0/24", "172.16.0.0/24"}, true)
		if len(rules) != 6 {
			t.Fatalf("want 6 rules, got %d", len(rules))
		}
	})
	t.Run("empty routes", func(t *testing.T) {
		if rules := buildAdvertisedRouteRules("wg0", "10.0.0.0/24", nil, true); len(rules) != 0 {
			t.Fatalf("want no rules, got %+v", rules)
		}
	})
}

func TestFirewallCleanup_ConcurrentRuleRemoval(t *testing.T) {
	dir := t.TempDir()
	script := `#!/bin/sh
for arg in "$@"; do
  case "$arg" in
    --version) echo 'iptables v1.8.10 (nf_tables)'; exit 0;;
    -C) exit 0;;
    -D)
      if [ "$WG_TEST_PERMISSION_ERROR" = 1 ]; then
        echo 'Permission denied (you must be root)' >&2
        exit 4
      fi
      echo 'Bad rule (does a matching rule exist in that chain?).' >&2
      exit 1;;
  esac
done
exit 0
`
	if err := os.WriteFile(filepath.Join(dir, "iptables"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	logger := logrus.New()
	logger.SetOutput(io.Discard)
	t.Run("already deleted rules are successful cleanup", func(t *testing.T) {
		manager := newFirewallManager(logrus.NewEntry(logger))
		if err := manager.ApplyRelayRules("wg0", "10.0.0.0/24"); err != nil {
			t.Fatal(err)
		}
		if err := manager.Cleanup("wg0"); err != nil {
			t.Fatalf("concurrently removed rule must not fail cleanup: %v", err)
		}
	})
	t.Run("permission failures remain visible", func(t *testing.T) {
		t.Setenv("WG_TEST_PERMISSION_ERROR", "1")
		manager := newFirewallManager(logrus.NewEntry(logger))
		if err := manager.ApplyRelayRules("wg0", "10.0.0.0/24"); err != nil {
			t.Fatal(err)
		}
		if err := manager.Cleanup("wg0"); err == nil || !strings.Contains(err.Error(), "Permission denied") {
			t.Fatalf("permission failure must propagate: %v", err)
		}
	})
}

func TestApplyInterfaceRules_MissingIPTablesDegrades(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	logger := logrus.New()
	logger.SetOutput(io.Discard)

	t.Run("degrades when iptables is missing and masquerade is off", func(t *testing.T) {
		manager := newFirewallManager(logrus.NewEntry(logger))
		if err := manager.ApplyInterfaceRules("wg0", "10.0.0.0/24", nil, false); err != nil {
			t.Fatalf("expected graceful degradation without iptables, got: %v", err)
		}
		if err := manager.ApplyInterfaceRules("wg0", "10.0.0.0/24", []string{"192.168.1.0/24"}, false); err != nil {
			t.Fatalf("expected graceful degradation without masquerade, got: %v", err)
		}
		if err := manager.Cleanup("wg0"); err != nil {
			t.Fatalf("cleanup after skipped firewall rules must succeed, got: %v", err)
		}
	})

	t.Run("fails when masquerade advertised routes require iptables", func(t *testing.T) {
		manager := newFirewallManager(logrus.NewEntry(logger))
		err := manager.ApplyInterfaceRules("wg0", "10.0.0.0/24", []string{"192.168.1.0/24"}, true)
		if !errors.Is(err, exec.ErrNotFound) {
			t.Fatalf("expected exec.ErrNotFound when masquerade is enabled without iptables, got: %v", err)
		}
	})
}
