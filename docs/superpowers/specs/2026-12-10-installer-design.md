# Kalzone installer: one command that asks, downloads and starts

## Why

`docker compose up` plus a hand-written `.env` works, but someone setting up a VPS has to know
which lines to write, that ports 80 and 443 must be free, that DNS must point at the server, and
that a 2 GB server needs smaller settings than an 8 GB one. The user asked for an `install.sh`
that prompts for all of that, downloads the compose file and picks settings for the server's
size. It replaces the spec's earlier "no install script" decision: the bare `compose.yml` route
stays and keeps working, `install.sh` becomes the front door. It also brings forward part of the
spec's step 3 (small-server defaults).

## What the person does

```
curl -fsSL https://github.com/klzn-labs/kalzone/releases/latest/download/install.sh | sudo bash
```

```
Kalzone installer
  ✓ x86-64 · Ubuntu 24.04 · 3.8 GB memory
  ✗ Docker not found. Install it now? [Y/n]
  ✓ ports 80 and 443 are free

Domain for your apps: acme.dev
Console address [kalzone.acme.dev]:
Email for HTTPS certificates (optional): me@acme.dev
Server size [2] (3.8 GB detected)
  1) small   2 GB   no tracing, 7 days of metrics
  2) medium  4 GB   no tracing, 15 days of metrics
  3) large   8 GB+  tracing on, 30 days of metrics
Alert webhook (Discord/Slack, optional):

DNS  kalzone.acme.dev → 203.0.113.7 ✓
     *.acme.dev       → not set ✗  add an A record, apps need it. Continue? [Y/n]

Starting Kalzone (first start takes 2–3 minutes)… ✓
Create your account: https://kalzone.acme.dev/join/…
```

Claude (or a person scripting it) runs the same thing without prompts:
`curl -fsSL …/install.sh | sudo bash -s -- --domain acme.dev --size medium --yes`.

## Decisions

| Topic | Decision | Whose |
|---|---|---|
| Installer | `install.sh` prompts, downloads `compose.yml`, picks a size, writes `.env`, starts, prints the setup link | user |
| Sizes | small 2 GB, medium 4 GB, large 8 GB+; detected memory picks the default | user asked for sizes; the three presets are my call, approved |
| One file | `compose.yml` stays one file; a size is a few `.env` lines (MySQL memory, metrics retention, Prometheus memory, tracing) and nothing set means medium | my call, approved |
| Location | `compose.yml` and `.env` live in `/opt/kalzone`, which is also `KALZONE_ROOT` | my call, approved |
| Re-runs | answers already in `.env` become the defaults; the same command reconfigures and upgrades | my call, approved |
| Flags | every prompt has a flag; `--yes` takes every default and never prompts | my call, approved |
| CI | the end-to-end test installs through `install.sh` | my call, approved |

## Sizes

| | small (under 3 GiB) | medium (under 7 GiB) | large |
|---|---|---|---|
| `KALZONE_MYSQL_BUFFER_POOL` | `128M` | `256M` | `1G` |
| `KALZONE_MYSQL_MEMORY` | `512m` | `768m` | `2g` |
| `KALZONE_METRICS_RETENTION` | `7d` | `15d` | `30d` |
| `KALZONE_PROMETHEUS_MEMORY` | `512m` | `768m` | `1g` |
| `COMPOSE_PROFILES` | unset | unset | `tracing` |

The medium values are `compose.yml`'s defaults, so a hand-written `.env` without them gets
medium. Tracing means Tempo: it stores traces and needs up to 512 MB. The OpenTelemetry
collector keeps running at every size, because the HTTP dashboard's request charts come from
its span metrics and Traefik sends its traces to it. With tracing off, `prepare` renders the
collector, Prometheus and Grafana without Tempo, so nothing points at a service that is not
there. Tracing is switched by Docker Compose's own `COMPOSE_PROFILES`, so one `.env` line
turns it on, and compose hands the same value to `prepare`.

## The installer

- `install/install.sh` in the repository, published with each release next to `compose.yml`
  and pinned to that release, like `compose.yml` is. The copy in the repository downloads
  `install/compose.yml` from `main` (the `edge` images).
- Checks, in order: Linux on x86-64 (the images are amd64 only), the install directory is
  writable (else: run with sudo), Docker with the Compose plugin (offers Docker's
  `get.docker.com` script when missing, needs root), memory (warns below 2 GB), ports 80 and
  443 free unless Kalzone's own Traefik holds them.
- Questions: domain (required), console host (default `kalzone.<domain>`), certificate email,
  size, alert webhook. Answers are validated as `prepare` validates them, so a typo is caught
  before anything starts.
- DNS check, only with HTTPS on: the console host and a random name under the domain must
  resolve to the server's public IP (asked from `api.ipify.org`, falling back to the first
  local address). A mismatch warns, prints the exact A records to add, and asks whether to
  continue; `--yes` continues.
- Writes `compose.yml` (downloaded) and `.env` (mode 600) into the directory. `.env` keeps every
  line the installer does not manage, so a pinned `KALZONE_VERSION` or later GitHub settings
  survive a re-run. Does not write `KALZONE_VERSION`, so re-running a newer `install.sh`
  upgrades.
- Starts with `docker compose up -d`, waits up to 5 minutes for the console's `/healthz`
  through Traefik on 127.0.0.1, then prints the setup link from
  `controlplane setup-link`, or the console address when an owner already exists.
- Reads answers from `/dev/tty`, so `curl … | sudo bash` can still prompt. With no terminal it
  behaves as `--yes`. The script body sits in functions and only `main` at the last line runs,
  so a download cut short runs nothing.

## Non-goals

Uninstall, backups, non-Linux hosts, ARM, choosing a registry (step 4's setup page), firewall
setup, swap creation.

## Left to the builder

Wording of messages beyond the sketch above, how progress is shown while waiting, the unit
test layout for the script's functions.
