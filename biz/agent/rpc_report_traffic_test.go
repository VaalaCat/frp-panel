package agent

import (
	"context"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/fatedier/frp/pkg/metrics/mem"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
)

type trafficTestMaster struct {
	*syncTestMaster
	requests []*pb.ReportFRPTrafficRequest
}

func (m *trafficTestMaster) Call() pb.MasterClient { return m }
func (m *trafficTestMaster) ReportFRPTraffic(_ context.Context, req *pb.ReportFRPTrafficRequest, _ ...grpc.CallOption) (*pb.CommonResponse, error) {
	m.requests = append(m.requests, req)
	return &pb.CommonResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}}, nil
}

func TestTrafficReportsObservedCounterReset(t *testing.T) {
	master := &trafficTestMaster{syncTestMaster: &syncTestMaster{}}
	instance := newSyncTestApp(master.syncTestMaster)
	instance.SetMasterCli(master)
	controller := NewAgentController(instance).(*agentControllerImpl)
	name := uuid.NewString()
	mem.ServerMetrics.NewProxy(name, "tcp")
	defer mem.ServerMetrics.CloseProxy(name, "tcp")
	mem.ServerMetrics.AddTrafficIn(name, "tcp", 100)
	sample := func(want int64) {
		t.Helper()
		master.requests = nil
		require.NoError(t, controller.reportFRPTraffic(context.Background(), &pb.AgentBase{AgentId: "agent"}, "session", "server"))
		for _, request := range master.requests {
			require.NotEmpty(t, request.GetProcessId())
			require.Positive(t, request.GetSequence())
			for _, item := range request.Samples {
				if item.ProxyName == name && item.Day == time.Now().Format(time.DateOnly) {
					require.Equal(t, want, item.TrafficIn)
					return
				}
			}
		}
		t.Fatal("current-day sample missing, including observed zero reset")
	}
	sample(100)
	// Changing proxy type replaces the FRP counter even in the same Agent process.
	mem.ServerMetrics.CloseProxy(name, "tcp")
	mem.ServerMetrics.NewProxy(name, "udp")
	mem.ServerMetrics.CloseProxy(name, "udp")
	mem.ServerMetrics.NewProxy(name, "tcp")
	sample(0)
	mem.ServerMetrics.AddTrafficIn(name, "tcp", 150)
	sample(150)
}
