package mux

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/net/http2"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

func TestStopClosesHTTP2ControlStreamAndConnection(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	server := grpc.NewServer()
	healthpb.RegisterHealthServer(server, health.NewServer())
	mux := NewMux(server, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("alive")) }), listener, nil)
	done := make(chan struct{})
	go func() { mux.Run(); close(done) }()
	t.Cleanup(mux.Stop)
	conn, err := net.Dial("tcp", listener.Addr().String())
	require.NoError(t, err)
	defer conn.Close()
	transport := &http2.Transport{}
	client, err := transport.NewClientConn(conn)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	address := "http://" + listener.Addr().String()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address+"/grpc.health.v1.Health/Watch", bytes.NewReader([]byte{0, 0, 0, 0, 0}))
	require.NoError(t, err)
	request.Header.Set("Content-Type", "application/grpc")
	request.Header.Set("TE", "trailers")
	response, err := client.RoundTrip(request)
	require.NoError(t, err)
	defer response.Body.Close()
	_, err = io.ReadFull(response.Body, make([]byte, 7))
	require.NoError(t, err, "control stream must be active before stop")
	mux.Stop()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("mux did not stop")
	}
	request, err = http.NewRequestWithContext(ctx, http.MethodGet, address+"/health", nil)
	require.NoError(t, err)
	response2, err := client.RoundTrip(request)
	if response2 != nil {
		response2.Body.Close()
	}
	require.Error(t, err, "old HTTP/2 connection must not serve API after stop")
	_, _ = io.ReadAll(response.Body)
	require.NoError(t, ctx.Err(), "control stream must close before the deadline")
}
