package conf

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseRPCConnInfo(t *testing.T) {
	for _, test := range []struct {
		url  string
		want ConnInfo
	}{
		{"grpc://master:9001", ConnInfo{Host: "master:9001", Scheme: GRPC}},
		{"ws://master:9881", ConnInfo{Host: "master:9881", Scheme: WS, Path: "/api/v2/wsgrpc"}},
		{"wss://master", ConnInfo{Host: "master", Scheme: WSS, Path: "/api/v2/wsgrpc"}},
		{"wss://master/", ConnInfo{Host: "master", Scheme: WSS, Path: "/api/v2/wsgrpc"}},
		{"wss://master/panel/api/v2/wsgrpc", ConnInfo{Host: "master", Scheme: WSS, Path: "/panel/api/v2/wsgrpc"}},
		{"wss://master/panel%20name/rpc", ConnInfo{Host: "master", Scheme: WSS, Path: "/panel%20name/rpc"}},
		{"grpc://[::1]:9001", ConnInfo{Host: "[::1]:9001", Scheme: GRPC}},
	} {
		t.Run(test.url, func(t *testing.T) {
			info, err := ParseRPCConnInfo(test.url)
			require.NoError(t, err)
			require.Equal(t, test.want, info)
		})
	}
	for _, raw := range []string{"", "master:9001", "http://master", "grpc://:9001", "grpc://master:bad", "wss://user:secret@master", "grpc://master:9882/path", "ws://master?token=x", "wss://master/rpc#fragment", "ws://master:65536"} {
		_, err := ParseRPCConnInfo(raw)
		require.Error(t, err, raw)
	}
}
