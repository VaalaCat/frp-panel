package agent

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/sirupsen/logrus"
	"google.golang.org/grpc"
)

type pullTestWireGuard struct {
	app.WireGuard
	base         *defs.WireGuardConfig
	needRecreate bool
	startErr     error
	updateErr    error
	patchErr     error
	updateCalls  int
	patchCalls   int
}

func (w *pullTestWireGuard) GetBaseIfceConfig() *defs.WireGuardConfig { return w.base }
func (w *pullTestWireGuard) NeedRecreate(*defs.WireGuardConfig) bool  { return w.needRecreate }
func (w *pullTestWireGuard) Start() error                             { return w.startErr }
func (w *pullTestWireGuard) UpdateAdjs(map[uint32]*pb.WireGuardLinks) error {
	w.updateCalls++
	return w.updateErr
}
func (w *pullTestWireGuard) PatchPeers([]*defs.WireGuardPeerConfig) (*app.WireGuardDiffPeersResponse, error) {
	w.patchCalls++
	return &app.WireGuardDiffPeersResponse{}, w.patchErr
}

func pullTestConfig(name string) *pb.WireGuardConfig {
	return &pb.WireGuardConfig{AgentId: "client", InterfaceName: name}
}

func pullTestService(name string) *pullTestWireGuard {
	return &pullTestWireGuard{base: &defs.WireGuardConfig{WireGuardConfig: pullTestConfig(name)}}
}

func TestSyncExistingWireGuard_UpdateAdjsFailureStopsBeforePatch(t *testing.T) {
	updateErr := errors.New("update adjs failed")
	wg := pullTestService("wg0")
	wg.updateErr = updateErr

	err := syncExistingWireGuard(logrus.New().WithField("test", t.Name()), wg,
		&defs.WireGuardConfig{WireGuardConfig: pullTestConfig("wg0")})

	if !errors.Is(err, updateErr) {
		t.Fatalf("expected wrapped UpdateAdjs error, got %v", err)
	}
	if got := wg.patchCalls; got != 0 {
		t.Fatalf("PatchPeers called after UpdateAdjs failure: %d", got)
	}
	if got := err.Error(); got == updateErr.Error() {
		t.Fatalf("error lacks stage context: %q", got)
	}
}

func TestSyncExistingWireGuard_PatchPeersFailureReturnsStageError(t *testing.T) {
	patchErr := errors.New("patch peers failed")
	wg := pullTestService("wg0")
	wg.patchErr = patchErr

	err := syncExistingWireGuard(logrus.New().WithField("test", t.Name()), wg,
		&defs.WireGuardConfig{WireGuardConfig: pullTestConfig("wg0")})

	if !errors.Is(err, patchErr) {
		t.Fatalf("expected wrapped PatchPeers error, got %v", err)
	}
	if wg.updateCalls != 1 || wg.patchCalls != 1 {
		t.Fatalf("unexpected calls: UpdateAdjs=%d PatchPeers=%d", wg.updateCalls, wg.patchCalls)
	}
	if got := err.Error(); got == patchErr.Error() {
		t.Fatalf("error lacks stage context: %q", got)
	}
}

func TestSyncExistingWireGuard_SuccessAndNilBoundary(t *testing.T) {
	wg := pullTestService("wg0")
	log := logrus.New().WithField("test", t.Name())

	if err := syncExistingWireGuard(log, wg,
		&defs.WireGuardConfig{WireGuardConfig: pullTestConfig("wg0")}); err != nil {
		t.Fatalf("success returned error: %v", err)
	}
	if wg.updateCalls != 1 || wg.patchCalls != 1 {
		t.Fatalf("unexpected calls: UpdateAdjs=%d PatchPeers=%d", wg.updateCalls, wg.patchCalls)
	}
	if err := syncExistingWireGuard(log, nil, nil); err != nil {
		t.Fatalf("nil boundary returned error: %v", err)
	}
}

type pullTestPBMaster struct {
	block func()
	pb.MasterClient
	response *pb.ListAgentWireGuardsResponse
	err      error
}

func (m *pullTestPBMaster) ListAgentWireGuards(context.Context, *pb.ListAgentWireGuardsRequest,
	...grpc.CallOption) (*pb.ListAgentWireGuardsResponse, error) {
	if m.block != nil {
		m.block()
	}
	return m.response, m.err
}

type pullTestMaster struct{ client pb.MasterClient }

func (m *pullTestMaster) Call() pb.MasterClient { return m.client }

type pullTestWireGuardManager struct {
	app.WireGuardManager
	services   map[string]*pullTestWireGuard
	createErrs map[string]error
	startErrs  map[string]error
	removeErrs map[string]error
	created    []string
	removed    []string
}

func (m *pullTestWireGuardManager) GetAllServices() []app.WireGuard {
	services := make([]app.WireGuard, 0, len(m.services))
	for _, service := range m.services {
		services = append(services, service)
	}
	return services
}

func (m *pullTestWireGuardManager) GetService(name string) (app.WireGuard, bool) {
	service, ok := m.services[name]
	return service, ok
}

func (m *pullTestWireGuardManager) RemoveService(name string) error {
	m.removed = append(m.removed, name)
	if err := m.removeErrs[name]; err != nil {
		return err
	}
	delete(m.services, name)
	return nil
}

func (m *pullTestWireGuardManager) CreateService(cfg *defs.WireGuardConfig) (app.WireGuard, error) {
	name := cfg.GetInterfaceName()
	m.created = append(m.created, name)
	if err := m.createErrs[name]; err != nil {
		return nil, err
	}
	service := pullTestService(name)
	service.startErr = m.startErrs[name]
	m.services[name] = service
	return service, nil
}

func newPullTestApp(configs []*pb.WireGuardConfig, manager *pullTestWireGuardManager) app.Application {
	appInstance := app.NewApp()
	appInstance.SetMasterCli(&pullTestMaster{client: &pullTestPBMaster{
		response: &pb.ListAgentWireGuardsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, WireguardConfigs: configs},
	}})
	appInstance.SetWireGuardManager(manager)
	return appInstance
}

func TestPullWireGuards_AggregatesFailuresAndContinues(t *testing.T) {
	updateErr := errors.New("apply update failed")
	createErr := errors.New("create failed")
	startErr := errors.New("start failed")
	rollbackRemoveErr := errors.New("rollback remove failed")
	orphanRemoveErr := errors.New("orphan remove failed")
	existing := pullTestService("wg-update")
	existing.updateErr = updateErr
	manager := &pullTestWireGuardManager{
		services: map[string]*pullTestWireGuard{
			"wg-update": existing,
			"wg-orphan": pullTestService("wg-orphan"),
		},
		createErrs: map[string]error{"wg-create-fail": createErr},
		startErrs:  map[string]error{"wg-start-fail": startErr},
		removeErrs: map[string]error{
			"wg-orphan":     orphanRemoveErr,
			"wg-start-fail": rollbackRemoveErr,
		},
	}
	configs := []*pb.WireGuardConfig{
		pullTestConfig("wg-update"),
		pullTestConfig("wg-create-fail"),
		pullTestConfig("wg-start-fail"),
		pullTestConfig("wg-success"),
	}

	var logs bytes.Buffer
	logger := logrus.New()
	logger.SetOutput(&logs)
	appInstance := newPullTestApp(configs, manager)
	appInstance.SetLogger(logger)
	err := PullWireGuards(app.NewContext(context.Background(), appInstance), "client", "")

	for _, wantErr := range []error{updateErr, createErr, startErr, rollbackRemoveErr, orphanRemoveErr} {
		if !errors.Is(err, wantErr) {
			t.Errorf("joined error does not contain %v: %v", wantErr, err)
		}
	}
	if _, ok := manager.services["wg-success"]; !ok {
		t.Fatal("processing stopped before the final successful config")
	}
	if strings.Contains(logs.String(), "rolled back") {
		t.Fatalf("log falsely claims rollback succeeded: %s", logs.String())
	}
}

func TestPullWireGuards_RecreateRemoveFailureDoesNotCreateSameName(t *testing.T) {
	removeErr := errors.New("remove existing failed")
	existing := pullTestService("wg-recreate")
	existing.needRecreate = true
	manager := &pullTestWireGuardManager{
		services:   map[string]*pullTestWireGuard{"wg-recreate": existing},
		createErrs: map[string]error{},
		startErrs:  map[string]error{},
		removeErrs: map[string]error{"wg-recreate": removeErr},
	}

	err := PullWireGuards(app.NewContext(context.Background(), newPullTestApp([]*pb.WireGuardConfig{pullTestConfig("wg-recreate")}, manager)),
		"client", "")

	if !errors.Is(err, removeErr) {
		t.Fatalf("expected wrapped remove error, got %v", err)
	}
	if len(manager.created) != 0 {
		t.Fatalf("CreateService called after RemoveService failed: %v", manager.created)
	}
}

func TestPullWireGuards_PreservesServicesOnInvalidList(t *testing.T) {
	for _, test := range []struct {
		name      string
		resp      *pb.ListAgentWireGuardsResponse
		err       error
		wantEmpty bool
	}{
		{name: "rpc error", err: errors.New("offline")},
		{name: "missing status", resp: &pb.ListAgentWireGuardsResponse{}},
		{name: "failed status", resp: &pb.ListAgentWireGuardsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_INVALID}}},
		{name: "nil item", resp: &pb.ListAgentWireGuardsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, WireguardConfigs: []*pb.WireGuardConfig{nil}}},
		{name: "empty name", resp: &pb.ListAgentWireGuardsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, WireguardConfigs: []*pb.WireGuardConfig{{AgentId: "agent"}}}},
		{name: "duplicate name", resp: &pb.ListAgentWireGuardsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, WireguardConfigs: []*pb.WireGuardConfig{{AgentId: "agent", InterfaceName: "wg0"}, {AgentId: "agent", InterfaceName: "wg0"}}}},
		{name: "wrong agent", resp: &pb.ListAgentWireGuardsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, WireguardConfigs: []*pb.WireGuardConfig{{AgentId: "other", InterfaceName: "wg0"}}}},
		{name: "valid empty list", resp: &pb.ListAgentWireGuardsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}}, wantEmpty: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			manager := &pullTestWireGuardManager{services: map[string]*pullTestWireGuard{"original": pullTestService("original")}}
			instance := newPullTestApp(nil, manager)
			instance.SetMasterCli(&pullTestMaster{client: &pullTestPBMaster{response: test.resp, err: test.err}})
			err := PullWireGuards(app.NewContext(context.Background(), instance), "agent", "secret")
			if test.wantEmpty {
				if err != nil || len(manager.services) != 0 {
					t.Fatalf("valid empty list did not clear services: %v", err)
				}
			} else if err == nil || manager.services["original"] == nil || len(manager.removed) != 0 {
				t.Fatalf("invalid list changed original service: error=%v removed=%v", err, manager.removed)
			}
		})
	}
}

func (m *pullTestWireGuardManager) StartService(name string) error { return m.services[name].Start() }

func TestPullWireGuards_IndependentApplications(t *testing.T) {
	firstManager := &pullTestWireGuardManager{services: map[string]*pullTestWireGuard{"old": pullTestService("old")}}
	secondManager := &pullTestWireGuardManager{services: map[string]*pullTestWireGuard{"old": pullTestService("old")}}
	first, second := newPullTestApp(nil, firstManager), newPullTestApp(nil, secondManager)
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	var once sync.Once
	first.GetMasterCli().Call().(*pullTestPBMaster).block = func() { once.Do(func() { close(entered); <-release }) }
	go func() { done <- PullWireGuards(app.NewContext(context.Background(), first), "first", "secret") }()
	<-entered
	err := PullWireGuards(app.NewContext(context.Background(), second), "second", "secret")
	close(release)
	firstErr := <-done
	if err != nil || firstErr != nil {
		t.Fatalf("pull errors: %v %v", err, firstErr)
	}
	if len(secondManager.services) != 0 {
		t.Fatal("second application's full pull was discarded")
	}
}
