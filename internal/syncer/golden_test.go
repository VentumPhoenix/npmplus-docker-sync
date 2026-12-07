package syncer

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/VentumPhoenix/npmplus-docker-sync/internal/certs"
	"github.com/VentumPhoenix/npmplus-docker-sync/internal/docker"
	"github.com/VentumPhoenix/npmplus-docker-sync/internal/npm"
)

// payloadOf runs the whole chain a real reconcile run takes - labels, target,
// resource, request body - and returns the JSON that would go over the wire.
func payloadOf(t *testing.T, c docker.Container, flavour npm.Flavour, list []npm.Certificate) []byte {
	t.Helper()
	return payloadFor(t, c, npm.Dialect{Flavour: flavour}, list)
}

// payloadFor is payloadOf for an explicit dialect.
func payloadFor(t *testing.T, c docker.Container, dialect npm.Dialect, list []npm.Certificate) []byte {
	t.Helper()

	res := docker.Parse(c, docker.ParseOptions{Prefix: "npm", ExposedByDefault: true})
	if len(res.Errors) > 0 {
		t.Fatalf("parse errors: %v", res.Errors)
	}
	if len(res.Targets) != 1 {
		t.Fatalf("expected exactly one target, got %d", len(res.Targets))
	}
	target := res.Targets[0]

	selection, err := certs.Resolve(target.Certificate, target.Domains(), list, certs.Options{Partial: certs.PartialPrimary})
	if err != nil {
		t.Fatalf("certificate: %v", err)
	}
	certificate := npm.CertificateRef(selection.ID)
	if selection.New {
		certificate = npm.NewCertificate()
	}

	resource := BuildResource(target, certificate, 0, "", "npm")
	npm.Conform(resource, dialect)
	payload, err := resource.Payload(dialect)
	if err != nil {
		t.Fatalf("payload: %v", err)
	}
	body, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return body
}

// TestGoldenRedthAndOwnSpelling is the compatibility guarantee of section 1.2:
// the same host written in Redth's syntax and in ours produces byte-identical
// request bodies.
func TestGoldenRedthAndOwnSpelling(t *testing.T) {
	t.Parallel()

	list := []npm.Certificate{{ID: 4, Provider: "letsencrypt", DomainNames: []string{"*.example.com"}, ExpiresOn: notBefore}}

	redth := docker.Container{ID: "web-id", Name: "web", Labels: map[string]string{
		"npm.proxy.domains":               "app.example.com",
		"npm.proxy.host":                  "192.168.1.50",
		"npm.proxy.port":                  "8080",
		"npm.proxy.scheme":                "http",
		"npm.proxy.ssl.force":             "true",
		"npm.proxy.ssl.http2":             "true",
		"npm.proxy.ssl.hsts":              "true",
		"npm.proxy.ssl.hsts.subdomains":   "true",
		"npm.proxy.websockets":            "true",
		"npm.proxy.caching":               "false",
		"npm.proxy.block_common_exploits": "true",
		"npm.proxy.advanced.config":       "client_max_body_size 0;",
	}}
	ours := docker.Container{ID: "web-id", Name: "web", Labels: map[string]string{
		"npm.proxy.domains":             "app.example.com",
		"npm.proxy.forward_host":        "192.168.1.50",
		"npm.proxy.forward_port":        "8080",
		"npm.proxy.forward_scheme":      "http",
		"npm.proxy.ssl_forced":          "true",
		"npm.proxy.ssl_http2":           "true",
		"npm.proxy.ssl_hsts":            "true",
		"npm.proxy.ssl_hsts_subdomains": "true",
		"npm.proxy.websockets":          "true",
		"npm.proxy.caching":             "false",
		"npm.proxy.block_exploits":      "true",
		"npm.proxy.advanced_config":     "client_max_body_size 0;",
	}}

	left := payloadOf(t, redth, npm.FlavourNPMplus, list)
	right := payloadOf(t, ours, npm.FlavourNPMplus, list)
	if !bytes.Equal(left, right) {
		t.Errorf("payloads differ\nredth:\n%s\nours:\n%s", left, right)
	}
}

// TestGoldenMinimalProxyHost pins the defaults of section 3.3: one label has to
// be enough for a complete, HTTPS-enabled host.
func TestGoldenMinimalProxyHost(t *testing.T) {
	t.Parallel()

	c := docker.Container{
		ID: "homepage-id", Name: "homepage",
		Labels: map[string]string{"npm.proxy.domains": "homepage.home.example.com"},
		Ports:  []docker.PortBinding{{Private: 3000, Type: "tcp"}},
	}
	list := []npm.Certificate{{ID: 12, Provider: "letsencrypt", DomainNames: []string{"*.home.example.com"}, ExpiresOn: notBefore}}

	want := `{
  "domain_names": [
    "homepage.home.example.com"
  ],
  "forward_scheme": "http",
  "forward_host": "homepage",
  "forward_port": 3000,
  "certificate_id": 12,
  "ssl_forced": true,
  "hsts_enabled": false,
  "hsts_subdomains": false,
  "trust_forwarded_proto": false,
  "http2_support": true,
  "npmplus_http3_support": true,
  "block_exploits": true,
  "caching_enabled": false,
  "allow_websocket_upgrade": true,
  "npmplus_access_list_ids": [],
  "npmplus_access_list_type": "public",
  "advanced_config": "# npmplus-docker-sync: managed from Docker labels, do not edit or remove this line | v=1 key=homepage.home.example.com container=homepage index=0 container_id=homepage-id prefix=npm",
  "npmplus_location_config": "",
  "locations": [],
  "npmplus_noindex": false,
  "npmplus_crowdsec_appsec": false,
  "npmplus_proxy_request_buffering": false,
  "npmplus_proxy_response_buffering": false,
  "npmplus_upstream_compression": false,
  "npmplus_fancyindex": false,
  "npmplus_auth_request": "none",
  "npmplus_auth_request_upstream": "",
  "meta": {
    "managed_by": "npmplus-docker-sync",
    "managed_container": "homepage",
    "managed_container_id": "homepage-id",
    "managed_index": 0,
    "managed_prefix": "npm"
  }
}`
	if got := string(payloadOf(t, c, npm.FlavourNPMplus, list)); got != want {
		t.Errorf("payload mismatch\n got:\n%s\nwant:\n%s", got, want)
	}
}

// TestGoldenUpstreamNPMPayload shows the same host against upstream
// nginx-proxy-manager: the NPMplus-only fields are simply absent.
//
// This host has no certificate, so http2_support is false here while the
// certificate-bearing host above keeps it true - the server turns HTTP/2 off
// without TLS, and normalizeSSL mirrors that.
func TestGoldenUpstreamNPMPayload(t *testing.T) {
	t.Parallel()

	c := docker.Container{
		ID: "homepage-id", Name: "homepage",
		Labels: map[string]string{"npm.proxy.domains": "homepage.home.example.com", "npm.proxy.port": "3000"},
	}

	want := `{
  "domain_names": [
    "homepage.home.example.com"
  ],
  "forward_scheme": "http",
  "forward_host": "homepage",
  "forward_port": 3000,
  "certificate_id": 0,
  "ssl_forced": false,
  "hsts_enabled": false,
  "hsts_subdomains": false,
  "trust_forwarded_proto": false,
  "http2_support": false,
  "block_exploits": true,
  "caching_enabled": false,
  "allow_websocket_upgrade": true,
  "access_list_id": 0,
  "advanced_config": "# npmplus-docker-sync: managed from Docker labels, do not edit or remove this line | v=1 key=homepage.home.example.com container=homepage index=0 container_id=homepage-id prefix=npm",
  "locations": [],
  "meta": {
    "managed_by": "npmplus-docker-sync",
    "managed_container": "homepage",
    "managed_container_id": "homepage-id",
    "managed_index": 0,
    "managed_prefix": "npm"
  }
}`
	if got := string(payloadOf(t, c, npm.FlavourNPM, nil)); got != want {
		t.Errorf("payload mismatch\n got:\n%s\nwant:\n%s", got, want)
	}
}

// TestGoldenStream covers Redth's stream labels end to end, including the
// certificate chosen by domain.
func TestGoldenStream(t *testing.T) {
	t.Parallel()

	c := docker.Container{ID: "db-id", Name: "db", Labels: map[string]string{
		"npm.stream.incoming.port": "5432",
		"npm.stream.forward.host":  "10.0.0.9",
		"npm.stream.forward.port":  "5432",
		"npm.stream.forward.tcp":   "true",
		"npm.stream.forward.udp":   "false",
		"npm.stream.ssl":           "db.example.com",
	}}
	list := []npm.Certificate{{ID: 7, Provider: "letsencrypt", DomainNames: []string{"db.example.com"}, ExpiresOn: notBefore}}

	want := `{
  "incoming_port": "5432",
  "forwarding_host": "10.0.0.9",
  "forwarding_port": "5432",
  "tcp_forwarding": true,
  "udp_forwarding": false,
  "certificate_id": 7,
  "npmplus_proxy_protocol_forwarding": false,
  "npmplus_proxy_tls": false,
  "npmplus_advanced_config": "# npmplus-docker-sync: managed from Docker labels, do not edit or remove this line | v=1 key=5432 container=db index=0 container_id=db-id prefix=npm",
  "npmplus_description": "db",
  "meta": {
    "managed_by": "npmplus-docker-sync",
    "managed_container": "db",
    "managed_container_id": "db-id",
    "managed_index": 0,
    "managed_prefix": "npm"
  }
}`
	if got := string(payloadOf(t, c, npm.FlavourNPMplus, list)); got != want {
		t.Errorf("payload mismatch\n got:\n%s\nwant:\n%s", got, want)
	}
}

// TestGoldenNPMplusWithoutMeta pins the body for an NPMplus release that moved
// the meta object into columns: no `meta`, no retired switches, the group in
// its own column - and the ownership in the marker, the only place left.
func TestGoldenNPMplusWithoutMeta(t *testing.T) {
	t.Parallel()

	c := docker.Container{
		ID: "homepage-id", Name: "homepage",
		Labels: map[string]string{
			"npm.proxy.domains": "homepage.home.example.com",
			"npm.proxy.port":    "3000",
			"npm.proxy.group":   "Production",
		},
	}
	list := []npm.Certificate{{ID: 12, Provider: "letsencrypt", DomainNames: []string{"*.home.example.com"}, ExpiresOn: notBefore}}

	want := `{
  "domain_names": [
    "homepage.home.example.com"
  ],
  "forward_scheme": "http",
  "forward_host": "homepage",
  "forward_port": 3000,
  "certificate_id": 12,
  "ssl_forced": true,
  "hsts_enabled": false,
  "hsts_subdomains": false,
  "npmplus_http3_support": true,
  "npmplus_access_list_ids": [],
  "npmplus_access_list_type": "public",
  "advanced_config": "# npmplus-docker-sync: managed from Docker labels, do not edit or remove this line | v=1 key=homepage.home.example.com container=homepage index=0 container_id=homepage-id prefix=npm",
  "npmplus_location_config": "",
  "locations": [],
  "npmplus_noindex": false,
  "npmplus_crowdsec_appsec": false,
  "npmplus_proxy_request_buffering": false,
  "npmplus_proxy_response_buffering": false,
  "npmplus_upstream_compression": false,
  "npmplus_fancyindex": false,
  "npmplus_auth_request": "none",
  "npmplus_auth_request_upstream": "",
  "npmplus_directory": "Production"
}`
	dialect := npm.Dialect{Flavour: npm.FlavourNPMplus, MetaRetired: true}
	if got := string(payloadFor(t, c, dialect, list)); got != want {
		t.Errorf("payload mismatch\n got:\n%s\nwant:\n%s", got, want)
	}
}

// TestGoldenAuthFallback pins what auth_request_fallback sends: with the
// upstream in place the label changes nothing, and `open` without it sends
// byte for byte the body of a host that never asked for forward
// authentication.
func TestGoldenAuthFallback(t *testing.T) {
	t.Parallel()

	host := func(labels map[string]string) docker.Container {
		all := map[string]string{
			"npm.proxy.domains":                 "app.example.com",
			"npm.proxy.port":                    "80",
			"npm.proxy.location.0.path":         "/api",
			"npm.proxy.location.0.forward_port": "9000",
		}
		for k, v := range labels {
			all[k] = v
		}
		return docker.Container{ID: "app-id", Name: "app", Labels: all}
	}
	body := func(c docker.Container, status docker.AuthStatus) string {
		res := docker.Parse(c, docker.ParseOptions{Prefix: "npm", ExposedByDefault: true})
		if len(res.Errors) > 0 || len(res.Targets) != 1 {
			t.Fatalf("parse: %v", res.Errors)
		}
		target := res.Targets[0]
		target = applyAuthFallback(target, decideAuthFallback(target, status))
		resource := BuildResource(target, npm.CertificateID{}, 0, "", "npm")
		dialect := npm.Dialect{Flavour: npm.FlavourNPMplus}
		npm.Conform(resource, dialect)
		payload, err := resource.Payload(dialect)
		if err != nil {
			t.Fatalf("payload: %v", err)
		}
		raw, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		return string(raw)
	}

	protected := host(map[string]string{"npm.proxy.auth_request": "authentik"})
	withFallback := host(map[string]string{
		"npm.proxy.auth_request": "authentik", "npm.proxy.auth_request_fallback": "open",
	})
	unprotected := host(nil)
	available := docker.AuthStatus{State: docker.AuthKnown, Providers: []string{"authentik"}}
	missing := docker.AuthStatus{State: docker.AuthKnown}

	if got, want := body(withFallback, available), body(protected, available); got != want {
		t.Errorf("the fallback label changes the body although the upstream exists\n got:\n%s\nwant:\n%s", got, want)
	}
	if !bytes.Contains([]byte(body(withFallback, available)), []byte(`"npmplus_auth_request": "authentik"`)) {
		t.Errorf("forward authentication missing from the protected body:\n%s", body(withFallback, available))
	}
	if got, want := body(withFallback, missing), body(unprotected, missing); got != want {
		t.Errorf("open without an upstream is not the unprotected body\n got:\n%s\nwant:\n%s", got, want)
	}
}
