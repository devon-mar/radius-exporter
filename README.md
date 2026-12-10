# radius-exporter

A Prometheus exporter similar to blackbox_exporter but for RADIUS servers.


## Usage
```
Usage of ./radius-exporter:
  -config string
        Path to the config file. (default "config.yml")
  -log.level string
        The log level. (default "info")
  -version
        Show the version
  -web.exporter-telemetry-path string
        Path under which to expose metrics about the exporter itself (disabled if empty)
  -web.listen-address string
        Address on which to expose metrics and web interface. (default ":9881")
  -web.telemetry-path string
        Path under which to expose metrics (default "/metrics")
```

## Probing

The exporter works like blackbox_exporter: each request to the telemetry path
(`/metrics` by default) runs one probe and returns its result. Both query
parameters are required:

- `target`: the RADIUS server to probe, e.g. `192.0.2.10:1812`
- `module`: the name of a module from the configuration file

```
curl 'http://localhost:9881/metrics?target=192.0.2.10:1812&module=module_name'
```

The exporter returns `400 Bad Request` if `target` or `module` is missing, or if
the module is not defined in the configuration.

The response contains only the probe results.

## Exporter metrics

Metrics about the exporter itself are served on a separate path, which is
disabled by default. Enable it with `-web.exporter-telemetry-path`, for example
`-web.exporter-telemetry-path=/internal/metrics`. It exposes:

- the standard Go runtime (`go_*`) and process (`process_*`) metrics
- `radius_exporter_build_info{version,revision}`
- `radius_exporter_probes_total{module,result}`: probes run, by result: `success`,
  `timeout` (no answer), `refused` (ICMP port unreachable) or `error` (anything
  else, e.g. an unreadable secret file)
- `radius_exporter_probe_duration_seconds{module}`: histogram of probe durations, including failed probes
- `radius_exporter_invalid_requests_total{reason}`: probe requests rejected with
  `400 Bad Request` (`no_target`, `no_module`, `unknown_module`)

## Configuration

```yaml
---
modules:
  module_name:
    # username or username_file is required.
    # Can also be specified through the environment variable
    # RADIUS_EXPORTER_<module name>_USERNAME
    username: radius-test
    username_file: /path/to/username
    # password or password_file is required.
    #
    # Can also be specified through the environment variable
    # RADIUS_EXPORTER_<module name>_PASSWORD
    password: radius-test
    password_file: /path/to/password
    # RADIUS shared secret.
    # secret or secret_file is required.
    #
    # Can also be specified through the environment variable
    # RADIUS_EXPORTER_<module name>_SECRET
    secret: radius-test
    secret_file: /path/to/secret
    # At least one of nas_id or nas_ip should be configured to comply with RFC2865 (4.1)
    nas_id: prometheus
    nas_ip: 192.0.2.1
    # Interval in seconds on which to resend packets.
    # Default: 0 (no retries)
    retry: 0
    # Maximum number of packet parsing and validation errors before
    # returning an error.
    max_packet_errors: 10
```
