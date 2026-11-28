//go:build !windows

package wg

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/wg/transport/ws"
	"github.com/gin-gonic/gin"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

func TestWSTransportGinHandlerDoesNotOverwriteOwnedResponse(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tests := []struct {
		name       string
		status     int
		body       string
		wantStatus int
	}{
		{name: "unauthorized", status: http.StatusUnauthorized, body: "Unauthorized\n", wantStatus: http.StatusUnauthorized},
		{name: "bad upgrade", status: http.StatusBadRequest, body: "Bad Request\n", wantStatus: http.StatusBadRequest},
		{name: "upgraded then failed", status: http.StatusSwitchingProtocols, wantStatus: http.StatusSwitchingProtocols},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			engine := gin.New()
			engine.Any("/ws", newWSTransportGinHandler(func(writer http.ResponseWriter, _ *http.Request) error {
				writer.WriteHeader(test.status)
				if test.body != "" {
					_, _ = writer.Write([]byte(test.body))
				}
				return errors.New("transport handler failed")
			}, nil))
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/ws", nil)
			engine.ServeHTTP(recorder, request)
			if recorder.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d", recorder.Code, test.wantStatus)
			}
			if got := recorder.Body.String(); got != test.body || strings.Contains(got, `"error"`) {
				t.Fatalf("response body = %q, want %q without appended JSON", got, test.body)
			}
		})
	}
}

func TestWSTransportGinHandlerPreservesRealAdmissionStatus(t *testing.T) {
	serverPrivate, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	clientPrivate, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	serverIdentity := ws.TransportIdentity{NetworkID: 1, WireGuardID: 1, PrivateKey: serverPrivate}
	agentIDentity := ws.TransportIdentity{NetworkID: 1, WireGuardID: 2, PrivateKey: clientPrivate}
	bind, err := ws.NewWSBind(nil, serverIdentity)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bind.ReplacePeerTargets([]ws.PeerTarget{{PeerID: 2, PublicKey: clientPrivate.PublicKey()}}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := bind.Open(0); err != nil {
		t.Fatal(err)
	}
	defer bind.Close()
	var reported int
	engine := gin.New()
	engine.Any("/ws", newWSTransportGinHandler(bind.HandleHTTP, func(error) { reported++ }))

	for _, test := range []struct {
		name   string
		header string
		status int
		body   string
	}{
		{name: "missing", status: http.StatusUnauthorized, body: "Unauthorized\n"},
		{name: "bad", header: "not-valid-base64", status: http.StatusUnauthorized, body: "Unauthorized\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/ws", nil)
			if test.header != "" {
				request.Header.Set(ws.WSTransAuthHeader, test.header)
			}
			engine.ServeHTTP(recorder, request)
			if recorder.Code != test.status || recorder.Body.String() != test.body {
				t.Fatalf("status=%d body=%q, want %d %q", recorder.Code, recorder.Body.String(), test.status, test.body)
			}
		})
	}

	auth := ws.NewAuthenticator(agentIDentity, nil, nil, nil)
	header, err := auth.BuildHeader(ws.PeerTarget{PeerID: 1, PublicKey: serverPrivate.PublicKey()}, pb.WSTransLane_WS_TRANS_LANE_PRIORITY, 0, 41)
	if err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/ws", nil)
	request.Header.Set(ws.WSTransAuthHeader, header)
	engine.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest || strings.Contains(recorder.Body.String(), `"error"`) {
		t.Fatalf("non-upgrade status=%d body=%q, want unmodified 400", recorder.Code, recorder.Body.String())
	}
	if reported != 3 {
		t.Fatalf("reported errors = %d, want 3", reported)
	}
}
