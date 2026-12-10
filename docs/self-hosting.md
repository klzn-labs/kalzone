# Self-hosting

Kalzone installs with one `compose.yml` and `docker compose up -d`.

## What you need

- An x86-64 (amd64) VPS with Docker and the Compose plugin; the images are not built for ARM yet. The stack uses about 1.2 GB of memory and fits a 4 GB VPS; a 2 GB VPS works with the small settings below.
- A domain you control.
- Two DNS records pointing at the VPS IP: `kalzone.example.com` and `*.example.com`.
- Ports 80 and 443 open and free, so no nginx or Apache on the host. The loopback ports 3000,
  8083, 8095, 9090 and 9091 must be free too; Cockpit takes 9090 on RHEL-family systems.

## Install

Create the DNS records before the first `up`: Traefik asks Let's Encrypt for the certificate
as soon as the route loads.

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

```
docker compose pull && docker compose up -d
```

To move to a new release, download its `compose.yml` first. To stay on one version, set
`KALZONE_VERSION` in `.env`.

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
