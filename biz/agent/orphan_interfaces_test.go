package agent

import (
	"reflect"
	"testing"
)

func desiredSet(names ...string) map[string]struct{} {
	m := make(map[string]struct{}, len(names))
	for _, n := range names {
		m[n] = struct{}{}
	}
	return m
}

// 核心：running 中不在 desired 的接口被识别为孤儿（保持顺序）。
func TestOrphanInterfaceNames_FindsUndesired(t *testing.T) {
	got := orphanInterfaceNames([]string{"wg0", "wg1", "wg2"}, desiredSet("wg0", "wg2"))
	if !reflect.DeepEqual(got, []string{"wg1"}) {
		t.Fatalf("want [wg1], got %v", got)
	}
}

// 成功路径：全部仍被期望 → 无孤儿。
func TestOrphanInterfaceNames_NoneWhenAllDesired(t *testing.T) {
	if got := orphanInterfaceNames([]string{"wg0", "wg1"}, desiredSet("wg0", "wg1")); len(got) != 0 {
		t.Fatalf("want none, got %v", got)
	}
}

// 边界：desired 为空（master 删光全部 wg）→ 所有运行接口都是孤儿（这正是早退短路漏掉的场景）。
func TestOrphanInterfaceNames_EmptyDesiredRemovesAll(t *testing.T) {
	got := orphanInterfaceNames([]string{"wg0", "wg1"}, desiredSet())
	if !reflect.DeepEqual(got, []string{"wg0", "wg1"}) {
		t.Fatalf("want all orphan, got %v", got)
	}
}

// 边界：无运行接口 → 无孤儿；空串接口名被跳过。
func TestOrphanInterfaceNames_EmptyRunningAndBlankSkipped(t *testing.T) {
	if got := orphanInterfaceNames(nil, desiredSet("wg0")); len(got) != 0 {
		t.Fatalf("want none for empty running, got %v", got)
	}
	if got := orphanInterfaceNames([]string{""}, desiredSet()); len(got) != 0 {
		t.Fatalf("blank iface name must be skipped, got %v", got)
	}
}
