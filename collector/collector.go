package collector

import (
	"context"
	"crypto/hmac"
	"crypto/md5"
	"fmt"
	"log/slog"
	"net"
	"os"
	"time"

	"github.com/devon-mar/radius-exporter/config"

	"github.com/prometheus/client_golang/prometheus"

	"layeh.com/radius"
	"layeh.com/radius/rfc2865"
	"layeh.com/radius/rfc2869"
)

const (
	namespace = "radius"
)

type Collector struct {
	Target       *string
	Module       *config.Module
	duration     prometheus.Gauge
	responseCode prometheus.Gauge
	success      prometheus.Gauge
	// Observe, if set, is called after each probe with its error (nil on
	// success) and duration.
	Observe func(err error, duration time.Duration)
}

func NewCollector(target *string, module *config.Module) Collector {
	return Collector{
		Target: target,
		Module: module,
		duration: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "scrape_duration_seconds",
			Help:      "RADIUS response time in seconds.",
		}),
		responseCode: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "response_code",
			Help:      "The RADIUS response code. Common values are Access-Accept(2) and Access-Reject(3).",
		}),
		success: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Name:      "success",
			Help:      "1 if the radius probe was successful.",
		}),
	}
}

// Describe implements prometheus.Collector
func (c Collector) Describe(ch chan<- *prometheus.Desc) {
	c.duration.Describe(ch)
	c.responseCode.Describe(ch)
	c.success.Describe(ch)
}

// Collect implements prometheus.Collector
func (c Collector) Collect(ch chan<- prometheus.Metric) {
	begin := time.Now()
	err := c.probe()
	if c.Observe != nil {
		c.Observe(err, time.Since(begin))
	}
	if err != nil {
		slog.Error("Probe failure. Error sending radius request.", "err", err, "target", *c.Target)
		c.success.Set(0)
	} else {
		slog.Debug("Probe success.", "target", *c.Target)
		c.success.Set(1)
	}

	c.duration.Collect(ch)
	c.responseCode.Collect(ch)
	c.success.Collect(ch)
}

func (c Collector) probe() error {
	username := c.Module.Username
	if c.Module.UsernameFile != "" {
		b, err := os.ReadFile(c.Module.UsernameFile)
		if err != nil {
			return fmt.Errorf("could not read username file: %w", err)
		}
		username = string(b)
	}

	password := c.Module.Password
	if c.Module.PasswordFile != "" {
		b, err := os.ReadFile(c.Module.PasswordFile)
		if err != nil {
			return fmt.Errorf("could not read password file: %w", err)
		}
		password = string(b)
	}

	secret := []byte(c.Module.Secret)
	if c.Module.SecretFile != "" {
		b, err := os.ReadFile(c.Module.SecretFile)
		if err != nil {
			return fmt.Errorf("could not read secret file: %w", err)
		}
		secret = b
	}

	zeroAuthenticator := []byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}

	hash := hmac.New(md5.New, secret)
	client := radius.Client{
		Retry:           time.Second * time.Duration(c.Module.RetrySeconds),
		MaxPacketErrors: c.Module.MaxPacketErrors,
	}

	packet := radius.New(radius.CodeAccessRequest, secret)
	err := rfc2869.MessageAuthenticator_Set(packet, zeroAuthenticator[0:16])
	if err != nil {
		return err
	}

	err = rfc2865.UserName_SetString(packet, username)
	if err != nil {
		return err
	}

	err = rfc2865.UserPassword_SetString(packet, password)
	if err != nil {
		return err
	}

	if c.Module.NasID != "" {
		err = rfc2865.NASIdentifier_SetString(packet, c.Module.NasID)
		if err != nil {
			return err
		}
	}
	if c.Module.NasIP.IsValid() {
		err = rfc2865.NASIPAddress_Add(packet, net.IP(c.Module.NasIP.AsSlice()))
		if err != nil {
			return err
		}
	}

	begin := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second*time.Duration(c.Module.TimeoutSeconds))
	defer cancel()
	encode, _ := packet.Encode()
	hash.Write(encode)
	err = rfc2869.MessageAuthenticator_Set(packet, hash.Sum(nil))
	if err != nil {
		return err
	}

	response, err := client.Exchange(ctx, packet, *c.Target)
	if err != nil {
		return err
	}
	c.responseCode.Set(float64(response.Code))
	c.duration.Set(time.Since(begin).Seconds())
	return nil
}
