# Operating a QueryLab demo

This is a proposed deployment runbook. Public deployment requires owner approval. The OCI host, Arm image, proxy rules and resource limits require staging validation.

## Capacity and costs

Start with one home-region VM.Standard.A1.Flex instance, 1 OCPU, 4 GB RAM and a 50 GB boot volume on an eligible Ubuntu image. A 31-day month consumes 744 OCPU-hours and 2,976 GB-hours. Oracle lists monthly A1 allowances of 1,500 OCPU-hours and 9,000 GB-hours, plus 200 GB combined block and boot storage. Check existing tenancy use, networking, image eligibility and the console estimate before provisioning. Use an existing hostname. If capacity is unavailable, wait or try another home-region availability domain. Idle instances can be reclaimed after a seven-day assessment period. Keep the release reproducible from source. [Oracle Always Free resources](https://docs.oracle.com/en-us/iaas/Content/FreeTier/freetier_topic-Always_Free_Resources.htm)

## Trust boundaries

| Threat | Control and residual risk |
| --- | --- |
| SQL injection, file reads or network access | Keep SQL, schema, generator and index definitions in reviewed code. Allow only bounded choices and parameterized values. Never mount credentials, user files, Docker sockets or cloud keys. Block container egress including cloud metadata at the host firewall. Uploaded databases or arbitrary SQL require a new isolation design. [SQLite security](https://www.sqlite.org/security.html) |
| CPU exhaustion and distorted timing | Run one Go process. Requests share one experiment slot and a global quota of 30 runs per minute. Extra processes multiply these limits. A restart resets the quota. Even valid requests can monopolize the slot. Track denials and restrict callers during abuse. |
| Oversized requests and spoofed client identity | Bind the host port to loopback and enforce a small body cap at the edge. The benchmark quota requires no client IP. If adding IP quotas later, verify the proxy peer across the Docker bridge before trusting forwarded headers. [Go HTTP server](https://pkg.go.dev/net/http#Server) |
| Memory exhaustion and software defects | Use a non-root image, bounded memory and processes, read-only root and private temporary storage. A container shares the kernel. Apply host and base-image security updates and rebuild regularly. A client timeout alone cannot cancel SQLite work. |

## Stage a release

1. On a patched host with Docker Engine and Caddy installed, keep incoming traffic restricted to the operator during staging. Restrict SSH to an administrative source. Keep port 8000 private at both OCI and host firewalls. Use a dedicated VM without an instance principal authorized to manage cloud resources.
2. From a clean, reviewed checkout, build natively for the target CPU. Record the commit, image ID, Go and SQLite versions. Check that the image runs as an unprivileged user, binds to 0.0.0.0:8000 **inside** the container and uses a single Go server.

```sh
docker build --pull -t querylab:staged .
docker image inspect querylab:staged --format '{{.Id}} {{.Config.User}} {{.Config.Cmd}}'
docker run -d --name querylab --restart unless-stopped \
  --publish 127.0.0.1:8000:8000 --read-only --tmpfs /tmp:rw,noexec,nosuid,size=16m \
  --cap-drop ALL --security-opt no-new-privileges:true --pids-limit 64 \
  --cpus 1 --memory 256m --memory-swap 256m \
  --log-opt max-size=5m --log-opt max-file=2 querylab:staged
curl -fsS http://127.0.0.1:8000/health
```

3. Point the existing DNS name to the VM. Replace the sample hostname in the Caddyfile. Validate with `caddy validate --config /etc/caddy/Caddyfile` before reloading. Public certificate challenges need reachable HTTP or HTTPS ports. Allow public traffic on TCP 80 and 443 only after approval and local checks. Keep Caddy’s data directory persistent. [Automatic HTTPS](https://caddyserver.com/docs/automatic-https) · [Body limits](https://caddyserver.com/docs/caddyfile/directives/request_body)

```caddyfile
lab.example.org {
    request_body {
        max_size 4KB
    }
    header {
        X-Content-Type-Options nosniff
        X-Frame-Options DENY
        Referrer-Policy no-referrer
    }
    reverse_proxy 127.0.0.1:8000
}
```

## Enable the PostgreSQL investigation

The command above starts SQLite only. For both labs provision a dedicated patched PostgreSQL instance on a private network shared with the app. Use an unprivileged login capped at five connections with only CONNECT and privileges on its own schema. Configure its search path and inject QUERYLAB_DSN through a protected runtime environment file outside the checkout using Docker's --env-file. Permit the app to reach only that database on the private network. Keep port 5432 closed to internet traffic. Use TLS with verified certificates for a remote host.

Begin staging with a separate 512 MiB database limit, 32 MiB shared buffers and 12 connections. Measure cgroup usage and disk growth on Arm before opening access. GET /health reports configuration and aggregate counters. Exercise an actual transaction to check reachability. Review the [concurrency protocol](CONCURRENCY.md) for failure cleanup. After abnormal termination inspect orphaned tables with the lab idle. The pool experiment opens at most five sessions. Run CLI investigations only on an otherwise idle lab instance. Browser experiments require explicit submission.

## Release gates and recovery

- Run the maximum allowed experiment three times sequentially through the UI. Check result equality, plans, elapsed time and memory with `docker stats querylab`. Reject the release on OOM, timeout, persistent memory growth or mismatched results. Record the host shape and throttle settings with the measurements. Shared VM timings vary.
- Submit two overlapping valid requests to `POST /api/run`. Verify only one executes, the other receives a controlled rejection and `/health` stays responsive. Verify malformed parameters never start a benchmark, a 5 KB request gets HTTP 413 and external connections to port 8000 fail.
- Test global quota rejection and recovery with a stubbed benchmark and controlled clock. Every visitor shares the budget. If abuse persists, restrict access at the edge. The sample proxy alone provides no distributed denial-of-service protection.
- Monitor health, rejected jobs, errors, disk use and container restarts. Inspect `docker logs --tail 100 querylab` and `docker inspect querylab --format '{{json .State}}'` on failure. Avoid logging request bodies. During an incident restrict ingress, preserve diagnostics, stop and rename the failing container, then repeat the run command with the previous known-good image ID. Recheck health and a complete experiment before reopening traffic.

Paced runs admit at most eight active operations, use at most five PostgreSQL connections across both variants and keep their queue within the admitted slots. The HOT CLI needs TEMP on the dedicated database and one session. Report import and settings links are processed in the browser. Treat imported measurements as unverified and replay through the validated configuration before acting on them.

The local investigate CLI uses its own QUERYLAB_INVESTIGATION_DSN for trusted workloads on disposable databases. Keep this variable and that database off the public service. Public HTTP retains bounded built-in workloads. CI exercises them with the experiment role after revoking default database and public schema grants. Public staging still needs authenticated ingress, host and proxy validation, network isolation and load tests on the actual VM.
