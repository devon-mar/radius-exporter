package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"syscall"
	"testing"

	"github.com/devon-mar/radius-exporter/config"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"layeh.com/radius"
)

const testSecret = "5ecr3t"

func startRadiusServer(t *testing.T) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ps := &radius.PacketServer{
		Handler: radius.HandlerFunc(func(w radius.ResponseWriter, r *radius.Request) {
			w.Write(r.Response(radius.CodeAccessAccept))
		}),
		SecretSource: radius.StaticSecretSource([]byte(testSecret)),
	}
	go ps.Serve(pc)
	t.Cleanup(func() { ps.Shutdown(t.Context()) })
	return pc.LocalAddr().String()
}

// unusedUDPAddr returns a local UDP address that nothing listens on.
func unusedUDPAddr(t *testing.T) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := pc.LocalAddr().String()
	pc.Close()
	return addr
}

func probe(t *testing.T, query string) int {
	t.Helper()
	rec := httptest.NewRecorder()
	metricsHandler(rec, httptest.NewRequest(http.MethodGet, "/metrics?"+query, nil))
	return rec.Code
}

func TestOpsMetrics(t *testing.T) {
	probesTotal.Reset()
	probeDuration.Reset()
	invalidRequestsTotal.Reset()

	exporterConfig = &config.Config{Modules: map[string]config.Module{
		"test": {Username: "u", Password: "p", Secret: testSecret, TimeoutSeconds: 1},
	}}

	for query, reason := range map[string]string{
		"module=test":           "no_target",
		"target=x":              "no_module",
		"target=x&module=other": "unknown_module",
	} {
		if code := probe(t, query); code != http.StatusBadRequest {
			t.Errorf("%s: got status %d, want 400", query, code)
		}
		if v := testutil.ToFloat64(invalidRequestsTotal.WithLabelValues(reason)); v != 1 {
			t.Errorf("invalid_requests_total{reason=%q} = %v, want 1", reason, v)
		}
	}

	if code := probe(t, "module=test&target="+startRadiusServer(t)); code != http.StatusOK {
		t.Fatalf("successful probe: got status %d", code)
	}
	if code := probe(t, "module=test&target="+unusedUDPAddr(t)); code != http.StatusOK {
		t.Fatalf("failed probe: got status %d", code)
	}

	// On Linux a probe to a closed local UDP port fails with ECONNREFUSED.
	for _, result := range []string{"success", "refused"} {
		if v := testutil.ToFloat64(probesTotal.WithLabelValues("test", result)); v != 1 {
			t.Errorf("probes_total{result=%q} = %v, want 1", result, v)
		}
	}
	if n := testutil.CollectAndCount(probeDuration); n != 1 {
		t.Errorf("probe_duration_seconds: got %d series, want 1", n)
	}

	mfs, err := newOpsRegistry().Gather()
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, mf := range mfs {
		names[mf.GetName()] = true
	}
	for _, want := range []string{
		"go_goroutines",
		"radius_exporter_build_info",
		"radius_exporter_probes_total",
		"radius_exporter_probe_duration_seconds",
		"radius_exporter_invalid_requests_total",
	} {
		if !names[want] {
			t.Errorf("ops registry is missing %s", want)
		}
	}
}

func TestProbeResult(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{nil, "success"},
		{context.DeadlineExceeded, "timeout"},
		{fmt.Errorf("exchange: %w", context.DeadlineExceeded), "timeout"},
		{&net.OpError{Op: "read", Net: "udp", Err: os.NewSyscallError("read", syscall.ECONNREFUSED)}, "refused"},
		{errors.New("could not read secret file"), "error"},
	} {
		if got := probeResult(tc.err); got != tc.want {
			t.Errorf("probeResult(%v) = %q, want %q", tc.err, got, tc.want)
		}
	}
}
