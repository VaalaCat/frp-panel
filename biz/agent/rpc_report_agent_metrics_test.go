package agent

import (
	"context"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
)

type metricsTestSession struct{ app.AgentRPCHandler }

func (metricsTestSession) GetSessionID() string { return "current" }

type metricsTestMaster struct {
	pb.MasterClient
	reports chan *pb.ReportAgentMetricsRequest
}

func (m metricsTestMaster) Call() pb.MasterClient { return m }

func (m metricsTestMaster) ReportAgentMetrics(ctx context.Context, req *pb.ReportAgentMetricsRequest, _ ...grpc.CallOption) (*pb.CommonResponse, error) {
	select {
	case m.reports <- req:
		return &pb.CommonResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestAgentMetricsEmptyAgent(t *testing.T) {
	instance := newSyncTestApp(nil)
	master := metricsTestMaster{reports: make(chan *pb.ReportAgentMetricsRequest)}
	instance.SetMasterCli(master)
	instance.SetAgentRPCHandler(metricsTestSession{})
	controller := NewAgentController(instance).(*agentControllerImpl)
	require.Empty(t, instance.GetFRPClientManager().List())
	require.Empty(t, instance.GetFRPServerManager().List())
	require.Empty(t, instance.GetWorkersManager().ListWorkers())

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan struct{})
	reportsDone := make(chan struct{})
	go func() {
		defer close(reportsDone)
		controller.runReports(ctx)
	}()
	ticks := make(chan time.Time, 2)
	go func() {
		defer close(done)
		controller.runAgentMetrics(ctx, ticks)
	}()
	for seq := uint64(1); seq <= 2; seq++ {
		ticks <- time.Now()
		select {
		case req := <-master.reports:
			require.Equal(t, seq, req.GetSequence())
			require.Equal(t, "current", req.GetSessionId())
			require.Equal(t, "agent", req.GetBase().GetAgentId())
			require.Positive(t, req.GetMetrics().GetSampledAtMs())
		case <-time.After(time.Second):
			t.Fatal("未收到节点指标")
		}
	}
	require.Empty(t, ticks)
	controller.RequestReport()
	require.Eventually(t, func() bool { return len(controller.pendingReports) == 0 }, time.Second, time.Millisecond)
	select {
	case <-master.reports:
		t.Fatal("实例报告触发了额外的主机采样")
	case <-time.After(20 * time.Millisecond):
	}
	cancel()
	select {
	case <-done:
		<-reportsDone
	case <-time.After(time.Second):
		t.Fatal("采样循环未随节点退出")
	}
}
