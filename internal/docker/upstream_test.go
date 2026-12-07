package docker

import (
	"context"
	"strings"
	"testing"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/network"
)

func TestParseUpstreamMode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		raw     string
		want    UpstreamMode
		wantErr bool
	}{
		{raw: "", want: UpstreamAuto},
		{raw: "auto", want: UpstreamAuto},
		{raw: "AUTO", want: UpstreamAuto},
		{raw: "name", want: UpstreamName},
		{raw: " names ", want: UpstreamName},
		{raw: "container", want: UpstreamName},
		{raw: "host", want: UpstreamHost},
		{raw: "published", want: UpstreamHost},
		{raw: "host-ip", want: UpstreamHost},
		{raw: "traefik", wantErr: true},
		{raw: "ip", wantErr: true},
	}

	for _, tc := range tests {
		got, err := ParseUpstreamMode(tc.raw)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseUpstreamMode(%q) error = nil, want an error", tc.raw)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseUpstreamMode(%q) error = %v", tc.raw, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseUpstreamMode(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

// gatewayHomed is a container on a shared network whose endpoint reports the
// Docker bridge gateway, with the app port published on the host.
func gatewayHomed() Container {
	return Container{
		ID:   "app-id",
		Name: "app",
		Networks: []Network{
			{Name: "backend", IPv4: "172.21.0.9", Gateway: "172.21.0.1"},
			{Name: "npm-frontend", IPv4: "172.30.0.9", Gateway: "172.30.0.1"},
		},
		Ports: []PortBinding{{Private: 80, Public: 8080, Type: "tcp"}},
	}
}

func hostModeContainer(extra map[string]string) Container {
	labels := map[string]string{
		"npm.enable":        "true",
		"npm.proxy.domains": "app.example.com",
		"npm.proxy.port":    "80",
	}
	for k, v := range extra {
		labels[k] = v
	}
	c := gatewayHomed()
	c.Labels = labels
	return c
}

func TestGatewayAddressSelection(t *testing.T) {
	t.Parallel()

	c := gatewayHomed()

	if got, ok := c.GatewayAddress([]string{"npm-frontend"}, true); !ok || got != "172.30.0.1" {
		t.Errorf("GatewayAddress() = %q, %t; want the gateway of the preferred network", got, ok)
	}
	if got, ok := c.GatewayAddress(nil, false); !ok || got != "172.21.0.1" {
		t.Errorf("GatewayAddress() = %q, %t; want the alphabetically first gateway", got, ok)
	}
	if _, ok := c.GatewayAddress([]string{"npm-frontend"}, true); !ok {
		t.Error("GatewayAddress() on a preferred network = not found, want the gateway")
	}

	lonely := Container{Networks: []Network{{Name: "other", IPv4: "172.22.0.4", Gateway: "172.22.0.1"}}}
	if _, ok := lonely.GatewayAddress([]string{"npm-frontend"}, true); ok {
		t.Error("strict GatewayAddress() for a foreign container = found, want none")
	}
	if _, ok := lonely.GatewayAddress([]string{"npm-frontend"}, false); !ok {
		t.Error("non-strict GatewayAddress() = not found, want the fallback gateway")
	}

	hostNet := Container{Networks: []Network{{Name: "host"}}}
	if _, ok := hostNet.GatewayAddress(nil, false); ok {
		t.Error("GatewayAddress() for a host-network endpoint = found, want none")
	}
}

// TestUpstreamHostModeUsesHostIPAndPublishedPort is the core of the mode:
// NPM on another machine reaches the app through the Docker host, so the
// upstream is the operator-set address and the published port.
func TestUpstreamHostModeUsesHostIPAndPublishedPort(t *testing.T) {
	t.Parallel()

	res := Parse(hostModeContainer(nil), ParseOptions{
		Prefix: "npm", ExposedByDefault: true,
		UpstreamMode: UpstreamHost, HostIP: "192.168.17.8",
		PreferNetworks: []string{"npm-frontend"},
	})
	if len(res.Errors) != 0 {
		t.Fatalf("Parse() errors = %v, want none", res.Errors)
	}
	if len(res.Targets) != 1 {
		t.Fatalf("Parse() = %d targets, want 1", len(res.Targets))
	}
	got := res.Targets[0]
	if got.ForwardHost != "192.168.17.8" {
		t.Errorf("ForwardHost = %q, want NPM_HOST_IP", got.ForwardHost)
	}
	if got.ForwardPort != 8080 {
		t.Errorf("ForwardPort = %d, want the published port 8080", got.ForwardPort)
	}
}

// TestUpstreamHostModeFallsBackToGateway: without NPM_HOST_IP the gateway of
// the shared network is the address, which is right when NPM runs on the same
// Docker host.
func TestUpstreamHostModeFallsBackToGateway(t *testing.T) {
	t.Parallel()

	res := Parse(hostModeContainer(nil), ParseOptions{
		Prefix: "npm", ExposedByDefault: true,
		UpstreamMode:   UpstreamHost,
		PreferNetworks: []string{"npm-frontend"},
	})
	if len(res.Errors) != 0 {
		t.Fatalf("Parse() errors = %v, want none", res.Errors)
	}
	got := res.Targets[0]
	if got.ForwardHost != "172.30.0.1" {
		t.Errorf("ForwardHost = %q, want the gateway of npm-frontend", got.ForwardHost)
	}
	if got.ForwardPort != 8080 {
		t.Errorf("ForwardPort = %d, want the published port 8080", got.ForwardPort)
	}
}

func TestUpstreamHostModeStrictNetworkError(t *testing.T) {
	t.Parallel()

	c := hostModeContainer(nil)
	c.Networks = []Network{{Name: "some-other-net", IPv4: "172.22.0.4", Gateway: "172.22.0.1"}}

	res := Parse(c, ParseOptions{
		Prefix: "npm", ExposedByDefault: true,
		UpstreamMode:   UpstreamHost,
		PreferNetworks: []string{"npm-frontend"}, StrictNetworks: true,
	})
	if len(res.Targets) != 0 {
		t.Fatalf("Parse() returned %d targets, want none", len(res.Targets))
	}
	if len(res.Errors) != 1 {
		t.Fatalf("Parse() errors = %v, want exactly one", res.Errors)
	}
	msg := res.Errors[0].Error()
	for _, want := range []string{"npm-frontend", "NPM_HOST_IP"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error %q does not mention %q", msg, want)
		}
	}
}

// TestUpstreamHostModeUnpublishedPort: a container port NPM cannot reach
// through a published port must be reported, not silently forwarded to the
// container-internal one.
func TestUpstreamHostModeUnpublishedPort(t *testing.T) {
	t.Parallel()

	c := hostModeContainer(map[string]string{"npm.proxy.port": "9090"})
	c.Ports = []PortBinding{{Private: 80, Public: 8080, Type: "tcp"}}

	res := Parse(c, ParseOptions{
		Prefix: "npm", ExposedByDefault: true,
		UpstreamMode: UpstreamHost, HostIP: "192.168.17.8",
	})
	if len(res.Targets) != 0 {
		t.Fatalf("Parse() returned %d targets, want none", len(res.Targets))
	}
	if len(res.Errors) != 1 {
		t.Fatalf("Parse() errors = %v, want exactly one", res.Errors)
	}
	msg := res.Errors[0].Error()
	for _, want := range []string{"9090", "not published"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error %q does not mention %q", msg, want)
		}
	}
}

// A stopped container reports neither address nor ports; host mode must not
// turn that into an error, the same way the other modes tolerate it.
func TestUpstreamHostModeStoppedContainer(t *testing.T) {
	t.Parallel()

	c := Container{
		ID: "app-id", Name: "app", State: "exited",
		Labels: map[string]string{
			"npm.enable":        "true",
			"npm.proxy.domains": "app.example.com",
		},
	}

	res := Parse(c, ParseOptions{
		Prefix: "npm", ExposedByDefault: true,
		UpstreamMode: UpstreamHost,
	})
	if len(res.Errors) != 0 {
		t.Fatalf("Parse() errors = %v, want none", res.Errors)
	}
	if len(res.Targets) != 1 {
		t.Fatalf("Parse() = %d targets, want 1", len(res.Targets))
	}
	if got := res.Targets[0]; got.ForwardHost != "" || got.ForwardPort != 0 {
		t.Errorf("stopped container = %q:%d, want empty host and port", got.ForwardHost, got.ForwardPort)
	}
}

// An explicit forward_host means the operator controls the address themselves,
// so neither the mode nor the published-port mapping may second-guess it.
func TestUpstreamHostModeExplicitForwardHostSkipsMapping(t *testing.T) {
	t.Parallel()

	res := Parse(hostModeContainer(map[string]string{"npm.proxy.forward_host": "10.1.2.3"}), ParseOptions{
		Prefix: "npm", ExposedByDefault: true,
		UpstreamMode: UpstreamHost, HostIP: "192.168.17.8",
	})
	if len(res.Errors) != 0 {
		t.Fatalf("Parse() errors = %v, want none", res.Errors)
	}
	got := res.Targets[0]
	if got.ForwardHost != "10.1.2.3" || got.ForwardPort != 80 {
		t.Errorf("explicit pair = %q:%d, want it untouched", got.ForwardHost, got.ForwardPort)
	}
}

// The resolve_ip label predates the mode and stays the per-container escape
// hatch: true means the container IP, false means the container name.
func TestResolveIPLabelOverridesHostMode(t *testing.T) {
	t.Parallel()

	opts := ParseOptions{
		Prefix: "npm", ExposedByDefault: true,
		UpstreamMode:   UpstreamHost,
		PreferNetworks: []string{"npm-frontend"},
	}

	res := Parse(hostModeContainer(map[string]string{"npm.proxy.resolve_ip": "true"}), opts)
	if len(res.Errors) != 0 {
		t.Fatalf("Parse() errors = %v, want none", res.Errors)
	}
	if got := res.Targets[0].ForwardHost; got != "172.30.0.9" {
		t.Errorf("resolve_ip=true = %q, want the container IP on the preferred network", got)
	}
	if got := res.Targets[0].ForwardPort; got != 80 {
		t.Errorf("ForwardPort = %d, want the container port: auto mode does not map", got)
	}

	res = Parse(hostModeContainer(map[string]string{"npm.proxy.resolve_ip": "false"}), opts)
	if len(res.Errors) != 0 {
		t.Fatalf("Parse() errors = %v, want none", res.Errors)
	}
	if got := res.Targets[0].ForwardHost; got != "app" {
		t.Errorf("resolve_ip=false = %q, want the container name", got)
	}
}

// TestUpstreamNameModeIgnoresResolveIP: with the mode pinned to name, the
// legacy default (ResolveIP on) must not resurrect the IP behaviour.
func TestUpstreamNameModeIgnoresResolveIP(t *testing.T) {
	t.Parallel()

	res := Parse(hostModeContainer(nil), ParseOptions{
		Prefix: "npm", ResolveIP: true, ExposedByDefault: true,
		UpstreamMode: UpstreamName,
	})
	if len(res.Errors) != 0 {
		t.Fatalf("Parse() errors = %v, want none", res.Errors)
	}
	if got := res.Targets[0].ForwardHost; got != "app" {
		t.Errorf("ForwardHost = %q, want the container name", got)
	}
	if got := res.Targets[0].ForwardPort; got != 80 {
		t.Errorf("ForwardPort = %d, want the container port", got)
	}
}

// Streams go through the same mapping: the forwarding port becomes the
// published one while the incoming port stays NPM's own listen port.
func TestUpstreamHostModeStream(t *testing.T) {
	t.Parallel()

	c := gatewayHomed()
	c.Labels = map[string]string{
		"npm.enable":               "true",
		"npm.stream.incoming_port": "9000",
		"npm.stream.forward_port":  "80",
	}

	res := Parse(c, ParseOptions{
		Prefix: "npm", ExposedByDefault: true,
		UpstreamMode: UpstreamHost, HostIP: "192.168.17.8",
	})
	if len(res.Errors) != 0 {
		t.Fatalf("Parse() errors = %v, want none", res.Errors)
	}
	got := res.Targets[0]
	if got.IncomingPort != 9000 || got.ForwardingHost != "192.168.17.8" || got.ForwardingPort != 8080 {
		t.Errorf("stream = incoming %d, %q:%d; want 9000, 192.168.17.8:8080",
			got.IncomingPort, got.ForwardingHost, got.ForwardingPort)
	}
}

// The listener has to carry the endpoint gateway into the parser, otherwise
// host mode without NPM_HOST_IP could never find an address.
func TestListenerMapsGatewayForHostMode(t *testing.T) {
	t.Parallel()

	api := &mockAPI{containers: []container.Summary{{
		ID:    "abc",
		Names: []string{"/app"},
		Labels: map[string]string{
			"npm.enable": "true", "npm.domains": "app.example.com", "npm.port": "80",
		},
		NetworkSettings: &container.NetworkSettingsSummary{
			Networks: map[string]*network.EndpointSettings{
				"npm": {IPAddress: "172.20.0.5", Gateway: "172.20.0.1"},
			},
		},
		Ports: []container.Port{{PrivatePort: 80, PublicPort: 8080, Type: "tcp"}},
	}}}

	targets, err := NewListener(api, ParseOptions{
		Prefix: "npm", ExposedByDefault: true,
		UpstreamMode:   UpstreamHost,
		PreferNetworks: []string{"npm"},
	}, nil).Targets(context.Background())
	if err != nil {
		t.Fatalf("Targets() error = %v", err)
	}
	if len(targets) != 1 {
		t.Fatalf("targets = %d, want 1", len(targets))
	}
	if got := targets[0].ForwardHost; got != "172.20.0.1" {
		t.Errorf("ForwardHost = %q, want the endpoint gateway", got)
	}
	if got := targets[0].ForwardPort; got != 8080 {
		t.Errorf("ForwardPort = %d, want the published port", got)
	}
}
