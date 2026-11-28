package agent

import (
	"errors"
	"testing"
)

type fakeMgr struct {
	svc       *fakeSvc
	removed   []string
	removeErr error
}

func (f *fakeMgr) StartService(string) error { return f.svc.Start() }

func (f *fakeMgr) RemoveService(n string) error { f.removed = append(f.removed, n); return f.removeErr }

type fakeSvc struct {
	startErr error
	started  int
}

func (f *fakeSvc) Start() error { f.started++; return f.startErr }

// 成功：Start 成功不回滚、返回 nil。
func TestStartServiceOrRollback_SuccessNoRemove(t *testing.T) {
	mgr, svc := &fakeMgr{}, &fakeSvc{}
	mgr.svc = svc
	if err := startServiceOrRollback(mgr, "wg0"); err != nil {
		t.Fatalf("want nil, got %v", err)
	}
	if len(mgr.removed) != 0 {
		t.Fatalf("success must not remove, removed=%v", mgr.removed)
	}
}

// 失败：Start 失败必须 RemoveService(ifaceName) 并原样返回 start 错误。
func TestStartServiceOrRollback_FailureRollsBack(t *testing.T) {
	startErr := errors.New("start boom")
	mgr, svc := &fakeMgr{}, &fakeSvc{startErr: startErr}
	mgr.svc = svc
	err := startServiceOrRollback(mgr, "wg0")
	if !errors.Is(err, startErr) {
		t.Fatalf("want start error, got %v", err)
	}
	if len(mgr.removed) != 1 || mgr.removed[0] != "wg0" {
		t.Fatalf("failure must remove wg0, removed=%v", mgr.removed)
	}
}

// 边界：回滚时 RemoveService 自身也报错，两个错误都必须保留供 pull 聚合。
func TestStartServiceOrRollback_JoinsRemoveError(t *testing.T) {
	startErr := errors.New("start boom")
	removeErr := errors.New("remove boom")
	mgr, svc := &fakeMgr{removeErr: removeErr}, &fakeSvc{startErr: startErr}
	mgr.svc = svc
	err := startServiceOrRollback(mgr, "wg0")
	if !errors.Is(err, startErr) || !errors.Is(err, removeErr) {
		t.Fatalf("want joined start and remove errors, got %v", err)
	}
}
