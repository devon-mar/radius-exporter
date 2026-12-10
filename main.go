package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/devon-mar/radius-exporter/collector"
	"github.com/devon-mar/radius-exporter/config"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var (
	showVer     = flag.Bool("version", false, "Show the version")
	configPath  = flag.String("config", "config.yml", "Path to the config file.")
	listenAddr  = flag.String("web.listen-address", ":9881", "Address on which to expose metrics and web interface.")
	metricsPath = flag.String("web.telemetry-path", "/metrics", "Path under which to expose metrics")
	opsPath     = flag.String("web.exporter-telemetry-path", "", "Path under which to expose metrics about the exporter itself (disabled if empty)")
	logLevel    = flag.String("log.level", "info", "The log level.")

	exporterConfig *config.Config

	exporterVersion = "DEVELOPMENT"
	exporterSha     = "abcd"
)

var (
	probesTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "radius_exporter_probes_total",
		Help: "Total number of probes run, by result (success, timeout, refused, error).",
	}, []string{"module", "result"})
	probeDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "radius_exporter_probe_duration_seconds",
		Help:    "Duration of probes, including failed ones.",
		Buckets: prometheus.DefBuckets,
	}, []string{"module"})
	invalidRequestsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "radius_exporter_invalid_requests_total",
		Help: "Total number of probe requests rejected with 400 Bad Request.",
	}, []string{"reason"})
)

// probeResult classifies a probe error for radius_exporter_probes_total.
func probeResult(err error) string {
	switch {
	case err == nil:
		return "success"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "refused"
	default:
		return "error"
	}
}

func newOpsRegistry() *prometheus.Registry {
	r := prometheus.NewRegistry()
	r.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Name:        "radius_exporter_build_info",
			Help:        "A metric with a constant '1' value labeled by version and revision.",
			ConstLabels: prometheus.Labels{"version": exporterVersion, "revision": exporterSha},
		}, func() float64 { return 1 }),
		probesTotal,
		probeDuration,
		invalidRequestsTotal,
	)
	return r
}

func metricsHandler(w http.ResponseWriter, r *http.Request) {
	target := r.URL.Query().Get("target")
	if target == "" {
		http.Error(w, "No target specified", http.StatusBadRequest)
		invalidRequestsTotal.WithLabelValues("no_target").Inc()
		slog.Error("No target specified.")
		return
	}

	moduleName := r.URL.Query().Get("module")
	if moduleName == "" {
		http.Error(w, "No module specified", http.StatusBadRequest)
		invalidRequestsTotal.WithLabelValues("no_module").Inc()
		slog.Debug("No module specified.")
		return
	}
	module, ok := exporterConfig.Modules[moduleName]
	if !ok {
		http.Error(w, "Unknown module", http.StatusBadRequest)
		invalidRequestsTotal.WithLabelValues("unknown_module").Inc()
		slog.Debug("Unknown module", "module", moduleName)
		return
	}

	registry := prometheus.NewRegistry()
	c := collector.NewCollector(&target, &module)
	c.Observe = func(err error, d time.Duration) {
		probesTotal.WithLabelValues(moduleName, probeResult(err)).Inc()
		probeDuration.WithLabelValues(moduleName).Observe(d.Seconds())
	}
	registry.MustRegister(c)
	handler := promhttp.HandlerFor(registry, promhttp.HandlerOpts{})
	handler.ServeHTTP(w, r)
}

func configureLog() {
	var slogLevel slog.Level

	if err := slogLevel.UnmarshalText([]byte(*logLevel)); err != nil {
		slog.Error("error parsing log level", "err", err)
		os.Exit(1)
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slogLevel}))
	slog.SetDefault(logger)
}

func main() {
	flag.Parse()

	if *showVer {
		fmt.Printf("Version: %s\n", exporterVersion)
		fmt.Printf("SHA: %s\n", exporterSha)
		os.Exit(0)
	}
	slog.Info("Starting RADIUS exporter")

	configureLog()

	c, err := config.LoadFromFile(*configPath)
	if err != nil {
		log.Fatal(err)
	}
	exporterConfig = c

	http.Handle(*metricsPath, http.HandlerFunc(metricsHandler))
	if *opsPath != "" {
		if *opsPath == *metricsPath {
			slog.Error("-web.exporter-telemetry-path must differ from -web.telemetry-path")
			os.Exit(1)
		}
		http.Handle(*opsPath, promhttp.HandlerFor(newOpsRegistry(), promhttp.HandlerOpts{}))
	}
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<html>
				<head><title>RADIUS Exporter</title></head>
				<body>
					<h1>RADIUS Exporter</h1>
					<a href="` + *metricsPath + `">Metrics</a></p>
				</body>
				</html>`))
	})

	server := http.Server{Addr: *listenAddr}
	idleConnsClosed := make(chan struct{})
	go func() {
		sigCh := make(chan os.Signal, 1)

		signal.Notify(sigCh, os.Interrupt)
		sig := <-sigCh
		slog.Warn("received signal", "signal", sig)

		if err := server.Shutdown(context.Background()); err != nil {
			slog.Error("HTTP server shutdown error", "err", err)
		}
		close(idleConnsClosed)
	}()

	if err := server.ListenAndServe(); err != http.ErrServerClosed {
		slog.Error("HTTP server ListenAndServe", "err", err)
	}

	<-idleConnsClosed
}
