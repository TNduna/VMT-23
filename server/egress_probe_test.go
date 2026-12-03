package server

// egress_probe_test.go — offline unit tests for egress probing.
// All servers run locally via httptest without accessing the public internet so CI never flakes.

import (
	"context"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeIPServer starts a mock IP echo server using documentation IP ranges to avoid confusion with real addresses.
func fakeIPServer(ip string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ip":"` + ip + `"}`))
	}))
}

// TestProbeEgress covers probeEgress input/response scenarios: success, invalid scheme, dead proxy, bad response, fallback.
// Each case supplies its own server and assertions, with t.Run subtest names pinpointing any failure.
func TestProbeEgress(t *testing.T) {
	okSrv := fakeIPServer("203.0.113.7")
	defer okSrv.Close()
	htmlSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html><body>access denied</body></html>"))
	}))
	defer htmlSrv.Close()
	deniedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusForbidden)
	}))
	defer deniedSrv.Close()
	fallbackSrv := fakeIPServer("203.0.113.42")
	defer fallbackSrv.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Host {
		case strings.TrimPrefix(okSrv.URL, "http://"):
			_, _ = w.Write([]byte(`{"ip":"203.0.113.7"}`))
		case strings.TrimPrefix(htmlSrv.URL, "http://"):
			_, _ = w.Write([]byte("<html><body>access denied</body></html>"))
		case strings.TrimPrefix(deniedSrv.URL, "http://"):
			http.Error(w, "nope", http.StatusForbidden)
		case strings.TrimPrefix(fallbackSrv.URL, "http://"):
			_, _ = w.Write([]byte(`{"ip":"203.0.113.42"}`))
		default:
			http.Error(w, "unknown target", http.StatusBadGateway)
		}
	}))
	defer proxy.Close()

	cases := []struct {
		name    string
		proxy   string
		probes  []string
		timeout time.Duration
		check   func(t *testing.T, res egressProbeResult)
	}{
		{
			name: "fetch IP through proxy", proxy: proxy.URL, probes: []string{okSrv.URL}, timeout: 5 * time.Second,
			check: func(t *testing.T, res egressProbeResult) {
				if !res.OK || res.ExitIP != "203.0.113.7" || res.Via != "http" {
					t.Fatalf("got %+v, want OK with via=http and IP=203.0.113.7", res)
				}
			},
		},
		{
			// Assert elapsed time to ensure no actual network call was attempted.
			name: "invalid scheme rejected locally", proxy: "ftp://127.0.0.1:21", probes: nil, timeout: time.Second,
			check: func(t *testing.T, res egressProbeResult) {
				if res.OK || res.Error == "" {
					t.Fatalf("invalid scheme should fail with reason, got %+v", res)
				}
				if res.LatencyMS > 500 {
					t.Fatalf("format validation should finish locally, latency %dms is too high", res.LatencyMS)
				}
				// A nil slice serializes as JSON null, which breaks frontend array handling.
				if res.Probes == nil {
					t.Fatal("probes must not be nil (serializes as JSON null)")
				}
			},
		},
		{
			// Core regression: valid syntax but closed port must be detected.
			name: "dead proxy reports error reason", proxy: "socks5://127.0.0.1:1",
			probes: []string{"http://example.invalid"}, timeout: 2 * time.Second,
			check: func(t *testing.T, res egressProbeResult) {
				if res.OK {
					t.Fatal("dead proxy must not succeed")
				}
				if len(res.Probes) == 0 || res.Probes[0].Error == "" {
					t.Fatalf("should attempt at least once and report error reason, got %+v", res.Probes)
				}
			},
		},
		{
			name: "HTML not treated as IP", proxy: proxy.URL, probes: []string{htmlSrv.URL}, timeout: 5 * time.Second,
			check: func(t *testing.T, res egressProbeResult) {
				if res.OK {
					t.Fatalf("block/error page must not be parsed as IP, got exit_ip=%q", res.ExitIP)
				}
			},
		},
		{
			name: "falls back to next probe on failure", proxy: proxy.URL,
			probes: []string{deniedSrv.URL, fallbackSrv.URL}, timeout: 5 * time.Second,
			check: func(t *testing.T, res egressProbeResult) {
				if !res.OK || res.ExitIP != "203.0.113.42" {
					t.Fatalf("should fall back to second probe and succeed, got %+v", res)
				}
				if len(res.Probes) != 2 {
					t.Fatalf("should record two attempts, got %d", len(res.Probes))
				}
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.check(t, probeEgress(context.Background(), c.proxy, "", c.probes, c.timeout))
		})
	}
}

// TestProbeEgressThroughProxy verifies that requests actually go through the proxy and populates via/via_label.
//
// This asserts that the proxy received the request rather than only checking the result:
// if Transport.Proxy were omitted, probing would still succeed via direct connection,
// creating the false appearance of proxying. The mock proxy returns an IP directly without
// forwarding (for plaintext HTTP through a proxy, Go sends the absolute URI to it).
func TestProbeEgressThroughProxy(t *testing.T) {
	var proxied int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&proxied, 1)
		_, _ = w.Write([]byte(`{"ip":"198.51.100.9"}`))
	}))
	defer proxy.Close()

	res := probeEgress(context.Background(), proxy.URL, "", []string{"http://example.invalid/ip"}, 5*time.Second)
	if !res.OK {
		t.Fatalf("probing through proxy should succeed: %s / %+v", res.Error, res.Probes)
	}
	if atomic.LoadInt32(&proxied) == 0 {
		t.Fatal("proxy received no requests — Transport did not use the proxy")
	}
	if res.ExitIP != "198.51.100.9" {
		t.Fatalf("exit IP = %q, want 198.51.100.9 returned by proxy", res.ExitIP)
	}
	if res.Via != "http" || res.ViaLabel != "HTTP proxy" {
		t.Fatalf("via/via_label incorrect: %q / %q", res.Via, res.ViaLabel)
	}
}

// TestProbeEgressTrustsCustomCA simulates the critical MITM path:
// omitting the CA must fail (proving trust is required), and passing it succeeds.
func TestProbeEgressTrustsCustomCA(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ip":"192.0.2.5"}`))
	}))
	defer srv.Close()

	caPath := filepath.Join(t.TempDir(), "ca.pem")
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(caPath, pemBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	if res := probeEgress(context.Background(), "", "", []string{srv.URL}, 5*time.Second); res.OK {
		t.Fatal("must not succeed without trusting self-signed CA")
	}
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			http.Error(w, "CONNECT required", http.StatusMethodNotAllowed)
			return
		}
		upstream, err := net.Dial("tcp", r.Host)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		client, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			_ = upstream.Close()
			return
		}
		_, _ = fmt.Fprint(rw, "HTTP/1.1 200 Connection Established\r\n\r\n")
		_ = rw.Flush()
		go func() {
			_, _ = io.Copy(upstream, client)
			_ = upstream.Close()
		}()
		_, _ = io.Copy(client, upstream)
		_ = client.Close()
	}))
	defer proxy.Close()
	res := probeEgress(context.Background(), proxy.URL, caPath, []string{srv.URL}, 5*time.Second)
	if !res.OK || res.ExitIP != "192.0.2.5" {
		t.Fatalf("should fetch IP after trusting CA, got %+v / %+v", res.Error, res.Probes)
	}
}

// TestJudgeEgress verifies the overall pass criterion: check (2) governs when a proxy is configured; check (1) only governs when (2) is skipped.
func TestJudgeEgress(t *testing.T) {
	ok := egressProbeResult{OK: true, ExitIP: "1.2.3.4"}
	bad := egressProbeResult{OK: false, Error: "x"}

	cases := []struct {
		name string
		rep  egressReport
		want bool
	}{
		{"no proxy: direct only", egressReport{Checks: []egressCheck{
			{Key: "direct", Result: ok}, {Key: "global", Skipped: true},
		}}, true},
		{"proxy configured and reachable", egressReport{Checks: []egressCheck{
			{Key: "direct", Result: ok}, {Key: "global", Result: ok},
		}}, true},
		// Critical criterion: if direct works but proxy fails, overall must fail instead of showing green.
		{"direct ok but proxy down", egressReport{Checks: []egressCheck{
			{Key: "direct", Result: ok}, {Key: "global", Result: bad},
		}}, false},
		{"proxy ok, direct down", egressReport{Checks: []egressCheck{
			{Key: "direct", Result: bad}, {Key: "global", Result: ok},
		}}, true},
		{"both checks fail", egressReport{Checks: []egressCheck{
			{Key: "direct", Result: bad}, {Key: "global", Result: bad},
		}}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := judgeEgress(c.rep); got != c.want {
				t.Fatalf("got %v want %v", got, c.want)
			}
		})
	}
}

// TestEgressWarnings covers triggering and non-triggering of all five warnings.
// Each case specifies substrings that must appear and must not appear.
func TestEgressWarnings(t *testing.T) {
	okChecks := []egressCheck{
		{Key: "direct", Result: egressProbeResult{OK: true, ExitIP: "9.9.9.9"}},
		{Key: "global", Result: egressProbeResult{OK: true, ExitIP: "8.8.8.8"}},
	}
	sameIP := []egressCheck{
		{Key: "direct", Result: egressProbeResult{OK: true, ExitIP: "9.9.9.9"}},
		{Key: "global", Result: egressProbeResult{OK: true, ExitIP: "9.9.9.9"}},
	}
	proxyDown := []egressCheck{
		{Key: "direct", Result: egressProbeResult{OK: true, ExitIP: "9.9.9.9"}},
		{Key: "global", Result: egressProbeResult{OK: false, Error: "connection refused"}},
	}

	cases := []struct {
		name    string
		rep     egressReport
		pending bool
		saved   string
		want    string // required substring (empty = skip check)
		wantNot string // forbidden substring
	}{
		{"W2 capture off + socks5", egressReport{Capture: false, Configured: "socks5://1.2.3.4:1080", Checks: okChecks},
			false, "socks5://1.2.3.4:1080", "python urllib", ""},
		{"W2 no false positive: saved proxy is http", egressReport{Capture: false, Configured: "socks5://1.2.3.4:1080", Checks: okChecks},
			true, "http://1.2.3.4:8080", "", "python urllib"},
		{"W2 no false negative: saved proxy is socks5", egressReport{Capture: false, Configured: "http://1.2.3.4:8080", Checks: okChecks},
			true, "socks5://1.2.3.4:1080", "python urllib", ""},
		{"W2 suppressed when proxy check fails", egressReport{Capture: false, Configured: "socks5://1.2.3.4:1080", Checks: proxyDown},
			false, "socks5://1.2.3.4:1080", "", "python urllib"},
		{"W3 direct and proxy IPs match", egressReport{Configured: "http://1.2.3.4:8080", Checks: sameIP},
			false, "", "Direct and proxy egress IP are the same", ""},
		{"W3 no false positive: distinct IPs", egressReport{Configured: "http://1.2.3.4:8080", Checks: okChecks},
			false, "", "", "Direct and proxy egress IP are the same"},
		{"W4 capture on + no proxy", egressReport{Capture: true, Configured: ""},
			false, "", "egress is still direct", ""},
		{"W4 no false positive: saved proxy still set", egressReport{Capture: true, Configured: ""},
			true, "http://1.2.3.4:8080", "", "global proxy is empty"},
		{"W1 unsaved form value", egressReport{Capture: false, Configured: "socks5://1.2.3.4:1080"},
			true, "", "not yet saved", ""},
		{"W5 loopback 127.0.0.1", egressReport{Configured: "http://127.0.0.1:7897"},
			false, "", "loopback address", ""},
		{"W5 loopback localhost", egressReport{Configured: "socks5://localhost:1080"},
			false, "", "loopback address", ""},
		{"W5 no false positive: LAN address", egressReport{Configured: "http://192.168.1.5:8080"},
			false, "", "", "loopback address"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := egressWarnings(c.rep, c.pending, c.saved)
			if c.want != "" && !hasSubstr(w, c.want) {
				t.Fatalf("should contain %q, actual %v", c.want, w)
			}
			if c.wantNot != "" && hasSubstr(w, c.wantNot) {
				t.Fatalf("should not contain %q, actual %v", c.wantNot, w)
			}
		})
	}
}

// TestSchemeLabel ensures the UI never shows raw fragments like "via http".
func TestSchemeLabel(t *testing.T) {
	cases := map[string]string{
		"http":    "HTTP proxy",
		"HTTPS":   "HTTPS proxy",
		"socks5":  "SOCKS5 proxy",
		"socks5h": "SOCKS5 proxy",
		"socks4":  "SOCKS4 proxy",
	}
	for in, want := range cases {
		if got := schemeLabel(in); got != want {
			t.Errorf("schemeLabel(%q)=%q, want %q", in, got, want)
		}
	}
}

// TestEgressTarget pins the core routing decision for check (2).
// Case 3 (capture on + unsaved) is error-prone: blindly routing through MITM would test the old proxy.
func TestEgressTarget(t *testing.T) {
	const (
		cfg  = "http://10.0.0.9:8080"
		mitm = "http://127.0.0.1:8788"
		ca   = "/app/data/traffic/_ca/mitmproxy-ca-cert.pem"
	)

	cases := []struct {
		name      string
		cfg       string
		capture   bool
		pending   bool
		agentPrxy string
		wantAddr  string
		wantCA    string
		wantViaM  bool
	}{
		{"capture off: use form value directly", cfg, false, false, mitm, cfg, "", false},
		{"capture off + unsaved: still use form value", cfg, false, true, mitm, cfg, "", false},
		{"capture on + saved: route via MITM with CA", cfg, true, false, mitm, mitm, ca, true},
		{"capture on + unsaved: bypass MITM", cfg, true, true, mitm, cfg, "", false},
		{"empty proxy: do not send request", "", true, false, mitm, "", "", false},
		// Edge case: capture is on but MITM address is unavailable; fall back to form value rather than returning empty.
		{"capture on but MITM address unavailable", cfg, true, false, "", cfg, "", false},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			addr, gotCA, viaM := egressTarget(c.cfg, c.capture, c.pending, c.agentPrxy, ca)
			if addr != c.wantAddr || gotCA != c.wantCA || viaM != c.wantViaM {
				t.Fatalf("got (addr=%q ca=%q viaMITM=%v), want (%q %q %v)",
					addr, gotCA, viaM, c.wantAddr, c.wantCA, c.wantViaM)
			}
		})
	}
}

// TestBuildProbeTransport covers three Transport invariants:
// direct mode ignores env vars, missing CA file errors, and invalid CA content errors.
func TestBuildProbeTransport(t *testing.T) {
	// Cannot test by sending a request after t.Setenv: ProxyFromEnvironment caches once per process,
	// so earlier tests would mask env changes and produce a false pass. Assert Proxy is nil directly.
	t.Run("direct ignores HTTP_PROXY", func(t *testing.T) {
		t.Setenv("HTTP_PROXY", "http://127.0.0.1:9")
		t.Setenv("HTTPS_PROXY", "http://127.0.0.1:9")
		tr, err := buildProbeTransport(nil, "")
		if err != nil {
			t.Fatalf("empty CA should not error: %v", err)
		}
		if tr.Proxy != nil {
			t.Fatal("direct Transport must not set Proxy, otherwise it would read HTTP_PROXY")
		}
	})

	t.Run("missing CA file", func(t *testing.T) {
		if _, err := buildProbeTransport(nil, "/nonexistent/ca.pem"); err == nil {
			t.Fatal("should return an error instead of silently falling back to a Transport that fails x509")
		}
	})

	t.Run("CA content is not PEM", func(t *testing.T) {
		bad := filepath.Join(t.TempDir(), "bad.pem")
		if err := os.WriteFile(bad, []byte("not a pem"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := buildProbeTransport(nil, bad); err == nil {
			t.Fatal("should return an error")
		}
	})
}

// hasSubstr reports whether any warning in list contains sub.
func hasSubstr(list []string, sub string) bool {
	for _, s := range list {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// TestValidateProbeURL pins probe_url boundaries: private networks allowed, loopback and link-local rejected.
func TestValidateProbeURL(t *testing.T) {
	t.Setenv(repeaterAllowLocalEnv, "1") // probe_url must not be affected by the repeater escape hatch

	ok := []string{
		"http://192.168.132.130:19000/", // primary use case for custom probe services
		"https://api.ipify.org?format=json",
		"http://10.0.0.5:8080/",
		"https://172.16.10.20/",
		"http://example.com/",
	}
	for _, raw := range ok {
		if _, err := validateProbeURL(raw); err != nil {
			t.Fatalf("%s should be allowed, got error %v", raw, err)
		}
	}

	bad := map[string]string{
		"ftp://example.com/":             "probe_url only supports http / https",
		"file:///etc/passwd":             "probe_url only supports http / https",
		"/relative/path":                 "probe_url only supports http / https",
		"http:///nohost":                 "probe_url missing hostname",
		"http://127.0.0.1:8080/":         "Rejected access to local/link-local address",
		"http://localhost:8080/":         "Rejected access to local/link-local address",
		"http://169.254.169.254/latest/": "Rejected access to local/link-local address",
		"http://[::1]:8080/":             "Rejected access to local/link-local address",
	}
	for raw, want := range bad {
		_, err := validateProbeURL(raw)
		if err == nil {
			t.Fatalf("%s should be rejected", raw)
		}
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error for %s should contain %q, got %v", raw, want, err)
		}
	}
}

// TestProbeCheckRedirect verifies per-hop redirect validation: cross-host, loopback, and excessive hops are blocked.
func TestProbeCheckRedirect(t *testing.T) {
	t.Setenv(repeaterAllowLocalEnv, "")

	via := []*http.Request{httptest.NewRequest(http.MethodGet, "https://api.ipify.org", nil)}
	if err := probeCheckRedirect(httptest.NewRequest(http.MethodGet, "https://api.ipify.org/ip", nil), via); err != nil {
		t.Fatalf("same-host redirect should be allowed, got %v", err)
	}
	if err := probeCheckRedirect(httptest.NewRequest(http.MethodGet, "https://ifconfig.me/ip", nil), via); err == nil {
		t.Fatal("cross-host public redirect must be rejected")
	}
	if err := probeCheckRedirect(httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/settings", nil), via); err == nil {
		t.Fatal("redirect to loopback must be rejected")
	}
	if err := probeCheckRedirect(httptest.NewRequest(http.MethodGet, "https://api.ipify.org", nil),
		[]*http.Request{via[0], via[0], via[0]}); err == nil {
		t.Fatal("more than 3 hops must be rejected")
	}

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ip":"203.0.113.9"}`))
	}))
	defer target.Close()
	redirector := httptest.NewServer(http.RedirectHandler(target.URL, http.StatusFound))
	defer redirector.Close()
	_, err := (&http.Client{CheckRedirect: probeCheckRedirect}).Get(redirector.URL)
	if err == nil || !strings.Contains(err.Error(), "Rejected cross-host redirect") {
		t.Fatalf("httptest cross-host 302 should fail, got %v", err)
	}
}

// TestProbeEgressBlocksLoopback verifies dial-time blocking of loopback addresses
// (defense-in-depth beyond URL validation against DNS resolving to 127.0.0.1).
func TestProbeEgressBlocksLoopback(t *testing.T) {
	t.Setenv(repeaterAllowLocalEnv, "1")
	srv := fakeIPServer("203.0.113.7")
	defer srv.Close()

	res := probeEgress(context.Background(), "", "", []string{srv.URL}, 2*time.Second)
	if res.OK {
		t.Fatalf("connecting to 127.0.0.1 should fail, got %+v", res)
	}
	if len(res.Probes) != 1 || !strings.Contains(res.Probes[0].Error, "Rejected access to local/link-local address") {
		t.Fatalf("error should state that loopback address was rejected, got %+v", res.Probes)
	}
	if strings.Contains(res.Probes[0].Error, repeaterAllowLocalEnv) {
		t.Fatalf("probe error must not mention repeater local escape hatch, got %+v", res.Probes[0])
	}
}

// TestMaskSecrets verifies that credentials are never leaked into UI-facing output.
func TestMaskSecrets(t *testing.T) {
	cases := map[string]string{
		"http://user:pass@192.168.1.5:8080": "http://***@192.168.1.5:8080",
		"http://192.168.1.5:8080":           "http://192.168.1.5:8080",
		`socks5://u:p@h:1080: dial tcp`:     "socks5://***@h:1080: dial tcp",
	}
	for in, want := range cases {
		if got := maskSecrets(in); got != want {
			t.Fatalf("maskSecrets(%q) = %q, want %q", in, got, want)
		}
	}
}
