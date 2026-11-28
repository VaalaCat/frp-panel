package multibind

import (
	"bytes"
	"errors"
	"github.com/sirupsen/logrus"
	"net"
	"testing"

	"golang.zx2c4.com/wireguard/conn"
)

func TestTransportNameForEndpoint(t *testing.T) {
	cases := map[string]string{
		"ws://1.2.3.4:8080/api/x": "ws",
		"wss://example.com/api/x": "ws",
		"1.2.3.4:51820":           "udp",
		"[2001:db8::1]:51820":     "udp",
		"":                        "udp", // 边界：空串按 udp 兜底
	}
	for in, want := range cases {
		if got := TransportNameForEndpoint(in); got != want {
			t.Fatalf("TransportNameForEndpoint(%q)=%q want %q", in, got, want)
		}
	}
}

type fakeBind struct{ conn.Bind }

func (f *fakeBind) Send(bufs [][]byte, ep conn.Endpoint) error { return nil }
func (f *fakeBind) BatchSize() int                             { return 1 }

type fakeEndpoint struct{ conn.Endpoint }

func TestMultiBindStats_SendCounts(t *testing.T) {
	tr := NewTransport(&fakeBind{}, "udp")
	mb := NewMultiBind(nil, tr)
	ep := NewMultiEndpoint(tr, &fakeEndpoint{})

	if err := mb.Send([][]byte{{1, 2}, {3}}, ep); err != nil {
		t.Fatal(err)
	}
	st := mb.StatsByTransport()["udp"]
	if st.TxPackets != 2 || st.TxBytes != 3 {
		t.Fatalf("unexpected stats: %+v", st)
	}
}

func TestMultiBindStats_RecvCounts(t *testing.T) {
	tr := NewTransport(&fakeBind{}, "udp")
	mb := NewMultiBind(nil, tr)

	inner := func(packets [][]byte, sizes []int, eps []conn.Endpoint) (int, error) {
		sizes[0], sizes[1] = 10, 5
		eps[0], eps[1] = &fakeEndpoint{}, &fakeEndpoint{}
		return 2, nil
	}
	wrapped := mb.recvWrapper(tr, inner)

	packets := make([][]byte, 4)
	sizes := make([]int, 4)
	eps := make([]conn.Endpoint, 4)
	n, err := wrapped(packets, sizes, eps)
	if err != nil || n != 2 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	st := mb.StatsByTransport()["udp"]
	if st.RxPackets != 2 || st.RxBytes != 15 {
		t.Fatalf("rx stats wrong: %+v", st)
	}
}

func TestMultiBindStats_RecvCountsPartialBatchWithError(t *testing.T) {
	tr := NewTransport(&fakeBind{}, "udp")
	mb := NewMultiBind(nil, tr)

	recvErr := errors.New("recv failed")
	inner := func(packets [][]byte, sizes []int, eps []conn.Endpoint) (int, error) {
		sizes[0] = 7
		eps[0] = &fakeEndpoint{}
		return 1, recvErr
	}
	wrapped := mb.recvWrapper(tr, inner)

	packets := make([][]byte, 4)
	sizes := make([]int, 4)
	eps := make([]conn.Endpoint, 4)
	n, err := wrapped(packets, sizes, eps)
	if !errors.Is(err, recvErr) || n != 1 {
		t.Fatalf("n=%d err=%v, want n=1 err=%v", n, err, recvErr)
	}
	// n>0 时即使返回 error，已收到的包也要计数
	st := mb.StatsByTransport()["udp"]
	if st.RxPackets != 1 || st.RxBytes != 7 {
		t.Fatalf("rx stats wrong: %+v", st)
	}
}

func TestMultiBindReceive_ClosedSocketIsNormalShutdown(t *testing.T) {
	socket, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	if err := socket.Close(); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	logger := logrus.New()
	logger.SetOutput(&output)
	transport := NewTransport(&fakeBind{}, "udp")
	bind := NewMultiBind(logrus.NewEntry(logger), transport)
	receive := bind.recvWrapper(transport, func(packets [][]byte, sizes []int, endpoints []conn.Endpoint) (int, error) {
		n, _, err := socket.ReadFromUDP(packets[0])
		return n, err
	})
	_, err = receive([][]byte{make([]byte, 16)}, make([]int, 1), make([]conn.Endpoint, 1))
	if !errors.Is(err, net.ErrClosed) {
		t.Fatalf("close error must reach the receive loop: %v", err)
	}
	if output.Len() != 0 {
		t.Fatalf("normal shutdown logged as a failure: %s", output.String())
	}
}
