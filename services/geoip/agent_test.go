package geoip

import (
	"testing"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/stretchr/testify/require"
)

func TestParseRemoteIP(t *testing.T) {
	for input, want := range map[string]string{
		"8.8.8.8":               "8.8.8.8",
		"8.8.8.8:53":            "8.8.8.8",
		"2001:4860:4860::8888":  "2001:4860:4860::8888",
		"[2001:4860::8888]:443": "2001:4860::8888",
		"[::ffff:8.8.8.8]:53":   "8.8.8.8",
		"[fe80::1%eth0]:443":    "fe80::1",
	} {
		require.Equal(t, want, ParseRemoteIP(input).String(), input)
	}
	require.False(t, ParseRemoteIP("example.com:443").IsValid())
}

func TestResolveAgentLocation(t *testing.T) {
	resolver := lookupFunc(func(ip string) *pb.GeoLocation {
		return &pb.GeoLocation{
			Source: pb.GeoSource_GEO_SOURCE_GEOIP,
			City:   ip,
		}
	})
	endpoints := []*models.Endpoint{
		{EndpointEntity: &models.EndpointEntity{Host: "example.com"}},
		{EndpointEntity: &models.EndpointEntity{Host: "192.168.1.1"}},
		{EndpointEntity: &models.EndpointEntity{Host: "192.0.2.1"}},
		{EndpointEntity: &models.EndpointEntity{Host: "2001:4860:4860::8888"}},
		{EndpointEntity: &models.EndpointEntity{Host: "8.8.8.8"}},
	}
	for _, remoteIP := range []string{"192.168.1.1", "[::1]:443", "169.254.1.1", "[fe80::1%eth0]:443", "100.64.0.1"} {
		require.True(t, NeedsAdvertisedEndpoint(remoteIP))
		require.Equal(t, "2001:4860:4860::8888", ResolveAgentLocation(resolver, remoteIP, endpoints).GetCity())
		require.Equal(t, pb.GeoSource_GEO_SOURCE_LAN, ResolveAgentLocation(resolver, remoteIP, endpoints[:3]).GetSource())
	}

	require.False(t, NeedsAdvertisedEndpoint("1.1.1.1:443"))
	require.Equal(t, "1.1.1.1", ResolveAgentLocation(resolver, "1.1.1.1:443", endpoints).GetCity())
	for _, remoteIP := range []string{"", "example.com:443", "203.0.113.1", "224.0.0.1", "::"} {
		require.False(t, NeedsAdvertisedEndpoint(remoteIP))
		require.Equal(t, pb.GeoSource_GEO_SOURCE_UNSPECIFIED, ResolveAgentLocation(resolver, remoteIP, endpoints).GetSource())
	}
	require.Equal(t, pb.GeoSource_GEO_SOURCE_LAN, ResolveAgentLocation(nil, "::1", nil).GetSource())
	require.Equal(t, pb.GeoSource_GEO_SOURCE_UNSPECIFIED, ResolveAgentLocation(nil, "8.8.8.8", nil).GetSource())
}

type lookupFunc func(string) *pb.GeoLocation

func (f lookupFunc) Lookup(ip string) *pb.GeoLocation {
	return f(ip)
}
