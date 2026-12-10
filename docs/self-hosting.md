# Self-hosting

Kalzone installs with one command that asks a few questions, or by hand with one `compose.yml`
and `docker compose up -d`.

## What you need

- An x86-64 (amd64) Linux VPS; the images are not built for ARM yet. The installer installs Docker and its Compose plugin
  when they are missing; to install by hand you need them already. The stack uses about 1.2 GB of memory and fits a 4 GB
  VPS; a 2 GB VPS works with the small size below.
- A domain you control.
- Two DNS records pointing at the VPS IP: `kalzone.example.com` and `*.example.com`.
- Ports 80 and 443 open and free, so no nginx or Apache on the host. The loopback ports 3000,
  8083, 8095, 9090 and 9091 must be free too; Cockpit takes 9090 on RHEL-family systems.

## Install

Create the DNS records first: Traefik asks Let's Encrypt for the certificates as soon as
Kalzone starts. Then run, on the server:

```
curl -fsSL https://github.com/klzn-labs/kalzone/releases/latest/download/install.sh | sudo bash
```

The installer checks the server: x86-64 Linux, Docker with the Compose plugin (it offers to
install Docker with Docker's `get.docker.com` script), the memory, and ports 80 and 443. It
asks for your domain, the console address, an email address for Let's Encrypt, the size and a
Discord webhook for alerts; only the domain is required. It checks that the DNS records point
at the server, writes `compose.yml` and `.env` to `/opt/kalzone`, starts Kalzone and prints:

```
Create your account: https://kalzone.example.com/join/…
```

Open the link, pick a username and password, and you become the owner. The page then shows an
agent token with the `claude mcp add` command to paste. The link works once and lasts 24 hours.
Run the installer again for a fresh one while there is no owner; once there is one, it prints
`Kalzone is running: https://kalzone.example.com` instead.

With `--yes`, or without a terminal, as when a script or an agent runs it, the installer asks
nothing and takes every default. Pass the answers as options:

```
curl -fsSL https://github.com/klzn-labs/kalzone/releases/latest/download/install.sh | sudo bash -s -- --domain example.com --size medium --yes
```

| Option | Sets | Default |
|---|---|---|
| `--domain example.com` | `KALZONE_DOMAIN` | required on the first install |
| `--host console.example.com` | `KALZONE_HOST` | `kalzone.<domain>` |
| `--email me@example.com` | `KALZONE_ACME_EMAIL` | none |
| `--size small`, `medium` or `large` | `KALZONE_SIZE` and its settings, see [Sizes](#sizes) | from the server's memory |
| `--webhook URL` | `KALZONE_ALERT_WEBHOOK`, a Discord webhook | none |
| `--http` | `KALZONE_HTTPS=off` | HTTPS on |
| `--version 0.2.0` | the release whose `compose.yml` is downloaded, `edge` or 0.2.0 and later; also moves a `KALZONE_VERSION` pin in `.env` | the pin in `.env`, else the installer's own release |
| `--dir PATH` | where `compose.yml` and `.env` go, and `KALZONE_ROOT` | `/opt/kalzone` |
| `--compose-url URL` | where `compose.yml` is downloaded from | the release's |
| `--yes` | asks nothing and takes every default | asks when there is a terminal |

On a later run the answers already in `.env` are the defaults. `--email ""` and `--webhook ""`
clear a stored value. `.env` keeps every line the installer does not manage, such as a pinned
`KALZONE_VERSION` or GitHub settings, but the installer rewrites `KALZONE_SIZE`, the size's
settings and `COMPOSE_PROFILES` on every run, so tracing comes only with size large. To turn
HTTPS back on after `--http`, delete the `KALZONE_HTTPS` line from `.env` and run the installer
again.

`.env` is readable by root only, so run later `docker compose` commands in `/opt/kalzone` with
`sudo`. If the installer stops at `docker compose up -d`, it shows the end of
`/opt/kalzone/install.log`; `sudo docker compose logs prepare` says which setting is wrong.

### Sizes

The installer picks the size from the server's memory, writes it to `.env` as `KALZONE_SIZE`
and writes the size's settings next to it. `compose.yml` without them runs medium.

| | small (under 3 GiB) | medium (under 7 GiB) | large |
|---|---|---|---|
| `KALZONE_MYSQL_BUFFER_POOL` | `128M` | `256M` | `1G` |
| `KALZONE_MYSQL_MEMORY` | `512m` | `768m` | `2g` |
| `KALZONE_METRICS_RETENTION` | `7d` | `15d` | `30d` |
| `KALZONE_PROMETHEUS_MEMORY` | `512m` | `768m` | `1g` |
| `COMPOSE_PROFILES` | unset | unset | `tracing` |

Tracing runs Tempo, which keeps traces and needs up to 512 MB more. Moving from large to a
smaller size removes it.

### Install by hand

Create the DNS records before the first `up`, then:

```
curl -fsSL https://github.com/klzn-labs/kalzone/releases/latest/download/compose.yml -o compose.yml
echo "KALZONE_DOMAIN=example.com" > .env
docker compose up -d
docker compose exec controlplane controlplane setup-link
```

The last command prints `https://kalzone.example.com/join/…`. If it prints nothing, run it again. Open it, pick a username and
password, and you become the owner. The page then shows an agent token with the
`claude mcp add` command to paste. The link works once and lasts 24 hours. Run the command
again for a fresh one while there is no owner.

If `up` prints only `service prepare didn't complete successfully`, run
`docker compose logs prepare`; it says which setting is wrong.

On a slow disk MySQL's first start can outlast its health check. Run `docker compose up -d`
again and it continues.

## Settings

Put settings in `.env` next to `compose.yml`.

| Variable | Default | Meaning |
|---|---|---|
| `KALZONE_DOMAIN` | required | your domain, like `example.com`; `docker compose up` stops without it |
| `KALZONE_HOST` | `kalzone.<domain>` | host name of the console |
| `KALZONE_HTTPS` | `on` | `on` serves HTTPS with Let's Encrypt certificates; `off` serves plain HTTP; only for trying Kalzone on your own machine, because on a server the password would cross the internet in the clear |
| `KALZONE_ACME_EMAIL` | empty | contact address sent to Let's Encrypt |
| `KALZONE_ALERT_WEBHOOK` | empty | Discord webhook that receives alerts and rollback messages; empty turns them off |
| `KALZONE_ROOT` | `/opt/kalzone` | host directory Kalzone writes its files to |
| `KALZONE_VERSION` | the release the file came from | image tag to run; `compose.yml` from the repository defaults to `edge` |
| `KALZONE_MYSQL_BUFFER_POOL` | `256M` | InnoDB buffer pool size of the platform database |
| `KALZONE_MYSQL_MEMORY` | `768m` | memory limit of the platform database |
| `KALZONE_METRICS_RETENTION` | `15d` | how long Prometheus keeps metrics |
| `KALZONE_PROMETHEUS_MEMORY` | `768m` | memory limit of Prometheus |
| `COMPOSE_PROFILES` | empty | `tracing` also runs Tempo, which keeps traces 3 days and needs up to 512 MB more |

After removing `tracing` from `COMPOSE_PROFILES`, run `docker compose rm -sf tempo`.

After you edit `.env`, run `docker compose up -d`; it renders the config again and restarts the
services that read it. After changing `KALZONE_HTTPS` or `KALZONE_ACME_EMAIL`, also run
`docker compose up -d --force-recreate traefik`.

If a later `up` fails at prepare, for example after a mistyped setting, `docker compose logs prepare`
says which setting is wrong. Until it is fixed the console, monitoring and the agent stay stopped
while apps keep serving. Fix `.env` and run `docker compose up -d` again.

## Upgrade

Run the installer again:

```
curl -fsSL https://github.com/klzn-labs/kalzone/releases/latest/download/install.sh | sudo bash
```

It downloads the new release's `compose.yml` and the images, keeps `.env`, where your answers
are the defaults, and runs `docker compose up -d`. Add `--yes` to keep every answer without being
asked. To stay on one version, set `KALZONE_VERSION` in `.env`: the installer then downloads that
release's `compose.yml`, and `--version` moves the pin. Without a pin it never writes
`KALZONE_VERSION`.

If you installed by hand, download the new release's `compose.yml` over the old one, then run:

```
docker compose pull && docker compose up -d
```

### Upgrading from 0.1.0

Tracing is now the `tracing` profile: put `COMPOSE_PROFILES=tracing` in `.env`, which the
installer does with size large, or else run `docker compose rm -sf tempo` after the upgrade. The
platform database's defaults dropped to `256M` of buffer pool and `768m` of memory; on an
install by hand, set `KALZONE_MYSQL_BUFFER_POOL=384M` and `KALZONE_MYSQL_MEMORY=1g` in `.env` to
keep the old values, while the installer sets them from the size. To move an install by hand to
the installer, run the installer with `--dir` set to the directory that holds its `compose.yml`
and `.env`.

## Where things live

Under `KALZONE_ROOT`:

| Path | Holds |
|---|---|
| `stack/` | the rendered config of every service |
| `dynamic/` | the routes Traefik reads |
| `secrets/platform/source` | the generated secrets; back this up |
| `state/` | the live rollout state deployctl keeps for each service |

The named Docker volumes hold the data: MySQL, NATS, Prometheus, Grafana, Loki, Alloy, Tempo
and the Let's Encrypt certificates. Do not run `docker compose down -v` unless you want them gone.

## Disks mounted later

node-exporter mounts `/` without `rslave`. A disk mounted after the stack started shows up in
metrics only after `docker compose restart node-exporter`.

## Try it on your machine

```
printf 'KALZONE_DOMAIN=localtest.me\nKALZONE_HTTPS=off\nKALZONE_ROOT=%s/kalzone\n' "$HOME" > .env
docker compose up -d
```

`localtest.me` and every name under it resolve to 127.0.0.1. The console is
`http://kalzone.localtest.me`. Keep the settings in `.env` so `exec`, `logs`, `ps` and `down`
see them too. `KALZONE_ROOT` must not change after the first start, or new secrets are generated
that do not match the MySQL volume. Docker Desktop on macOS does not share `/opt` by default,
which is why the example uses a directory under your home.
