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

The response contains only the probe results. The exporter does not expose
metrics about itself (Go runtime, process, or exporter metrics) on any path.

## Health check

`/-/healthy` returns `200 OK` while the exporter is running and can be used as a
liveness probe.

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
