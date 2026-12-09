# Kalzone, self-hosted — design

Date: 2026-12-09
Status: approved by the user on 2026-12-09
Continues "Kalzone as a self-hosted open-source platform" (2026-11-03), whose first piece is
local accounts ([2026-11-03-local-accounts-design.md](2026-11-03-local-accounts-design.md),
PR #82).

## 1. Why

Kalzone runs on one server and nobody else can run it. Terraform provisions that server over SSH
(kalzone-infra `terraform/host.tf`), its secrets come from a tfvars file, DNS is Porkbun, every
build goes through a GitHub App, and Kalzone deploys itself from GitHub Actions.

The user wants Kalzone to be something a person installs on their own VPS, in the user's words:
"You host → You setup → Claude does the rest". The person is the one described on 2026-11-03: a
developer building projects with AI at home, with little infra experience, who rents a VPS to put
those projects in front of people. They will probably ask their Claude to set everything up;
otherwise a `docker compose up` must do it. The work is judged on the user experience: how easy
Kalzone is to install and configure.

Kalzone stops being multi-tenant and team-focused. The team features stay in the code.

## 2. Goals, non-goals, anti-goals

Goals:

- A fresh VPS with Docker runs Kalzone with `docker compose up -d` and one setting, the domain.
- Setup ends with the `claude mcp add` command; from there Claude creates, builds and deploys
  apps.
- No GitHub App and no GitHub sign-in on a fresh install.
- Runs well on a 4 GB VPS.
- The user's own instance, platform.kalz.one, becomes such an install, in place.

Non-goals:

- Backups as a feature, OAuth for MCP, several hosts, an image registry on the VPS, building
  images on the VPS, email, switching an instance between GitHub and password sign-in.

Anti-goals (from 2026-11-03, still binding):

- **It does not work.** A fresh install where `docker compose up`, the setup link or sign-in
  fails.
- **It is invasive.** Anything that asks for a GitHub App or GitHub sign-in just to get in.
- **It leaks.** Secrets in readable places, links or tokens that can be guessed or reused, a
  build from a repo Kalzone does not know being trusted.

## 3. Decisions

| # | Topic | Decision | Whose |
|---|---|---|---|
| 1 | Structure | Same architecture: controlplane, host agent, deployctl, queued, Traefik, the compose stack. Teams stay in code and DB and leave the UI while there is one. | user |
| 2 | Official images | On the user's Docker Hub, `adrianozdp/kalzone-{controlplane,agent,queued}`, versioned. | user |
| 3 | Install | `docker compose up -d`, then `claude mcp add`. No install script, no Terraform. | user |
| 4 | Domain | Given before start; the person or Claude is prompted for it. | user |
| 5 | App images | Pushed to the person's own registry, usually Docker Hub; the setup asks for it. | user |
| 6 | Builds | GitHub Actions, as today. | user |
| 7 | GitHub App | None on a fresh install: a public, language-agnostic template repo that Claude uses as the base for new apps. | user |
| 8 | Server size | 4 GB VPS. | user |
| 9 | Database | Keep MySQL. | builder's call, answering the user's question about SQLite |
| 10 | The user's instance | Converted in place; there is no second VPS. | user |
| 11 | Auto-deploy | Unchanged: the per-service auto-build and auto-deploy-to-dev switches apply to template builds. | existing |
| 12 | Where deployctl and the stack live | Move from kalzone-infra (private) into this repo (public). | builder's call |
| 13 | Dev hosts | `<app>-dev.<domain>`, so one wildcard record covers every app. | builder's call |
| 14 | Docker Hub free plan | All apps share one private repo `<user>/kalzone-apps`, a tag per app; a repo per app is a setting. | builder's call |

## 4. Approaches considered

- **Domain.** Before start in `.env` (chosen: HTTPS from the first page, least code); in the
  setup page after a plain-HTTP start (setup password crosses the internet unencrypted, Traefik
  rewritten at runtime); no domain with sslip.io-style names (third-party DNS, Let's Encrypt rate
  limits unconfirmed, IP certificates last six days).
- **Builds.** GitHub Actions (chosen); Claude building on the person's computer (needs local
  Docker, slow cross-chip builds on Apple Silicon); building on the VPS from an upload (most new
  code, builds compete with apps for memory).
- **GitHub without the App.** A GitHub App per install through the manifest flow was the first
  proposal; the user chose a template repo instead: no App to create, no permission screens,
  Claude uses the person's own `gh`. The cost: Kalzone cannot start a build by itself.
- **Database.** SQLite was weighed and dropped: managed app databases need MySQL anyway, most of
  MySQL's memory is settings, and the move means rewriting 39 MySQL migrations, the MySQL error
  handling in 16 files and the test harness for about 200–300 MB.

## 5. Design

### 5.1 What the person does

```
DNS:   kalzone.example.com and *.example.com → VPS IP
curl -fsSL https://raw.githubusercontent.com/klzn-labs/kalzone/v1.0.0/install/compose.yml -o compose.yml
echo "KALZONE_DOMAIN=example.com" > .env
docker compose up -d
docker compose logs controlplane     → https://kalzone.example.com/join/…
browser: username + password → registry username + access token (checked live)
         → claude mcp add --transport http kalzone https://kalzone.example.com/mcp --header "Authorization: Bearer …"
Claude: "make me an app" → gh repo create … --template klzn-labs/kalzone-template → push → https://my-app.example.com
```

Or the person asks Claude to do it: the kalzone skill, made public, gains an "install Kalzone on
my VPS" part (SSH in, install Docker if missing, write `compose.yml` and `.env`, check DNS,
`docker compose up -d`, read the setup link, hand it over).

### 5.2 The compose install

- `install/compose.yml` in this repo holds every service of today's edge, obs, data and platform
  stacks. `KALZONE_DOMAIN` is required through `${KALZONE_DOMAIN:?…}`, so `docker compose up`
  stops before starting anything and prints the `.env` line to add. Every other setting has a
  default: `KALZONE_HOST` (console, default `kalzone.<domain>`), `KALZONE_VERSION` (default: the
  tag the file was published with), `KALZONE_TRACING`, the GitHub sign-in and App settings, the
  alert webhook.
- Everything Kalzone writes lives under one host directory, `KALZONE_ROOT` (default
  `/opt/kalzone`), laid out as `/opt/plateful` is today (`stack`, `config`, `secrets`, `dynamic`,
  `state`), because deployctl and the agent already work on that layout.
- Two one-shot steps run before the rest:
  - `prepare`, a subcommand of the controlplane image run as root, generates every missing
    secret (MySQL root, platform DB user, provisioner, exporter, secrets key, Grafana admin, Grafana
    JWT key, agent token, queues token, telemetry key and token, NATS password). It never
    overwrites one, so pre-seeded secrets win. It hands each container only the secrets it reads,
    as files owned by that container's user, and writes the controlplane's settings as the
    `config.yml` it already reads from `PLATFORM_PATH`. It then writes the stack's config files
    (Traefik static config and console route, Prometheus, Grafana, Loki, Alloy, Tempo, collector,
    NATS, the compose files deployctl runs), embedded in the binary and filled with the domain.
  - `init`, a one-shot `mysql:8.0` container, runs once MySQL is healthy and does what
    kalzone-infra `stack/scripts/up.sh` does today with the same SQL: the platform database and
    user, the exporter user, the provisioner user and the fencing of unmanaged schemas. Running it
    twice changes nothing.
  - Order comes from `depends_on` with `condition: service_completed_successfully`. MySQL reads
    its password from `MYSQL_ROOT_PASSWORD_FILE`, Grafana from `__FILE` variables and
    `$__file{}`, the agent and queue gateway from `*_FILE` variables.
- `KALZONE_HTTPS=off` serves the console and apps over plain HTTP on port 80, for trying Kalzone
  on a laptop with `localtest.me` and for the end-to-end test.
- deployctl and the stack files are copied from kalzone-infra into this repo: a public install
  cannot be built from a private repo, and it ends the "deployctl internal packages are not
  importable" workaround. The agent image ships deployctl. kalzone-infra keeps its own copy until
  platform.kalz.one is converted, so the live server is untouched by this work.
- The compose install uses `kalzone` where today's stack uses `plateful`: the root, the network,
  the compose project, the container labels. The controlplane's charts match both names until the
  conversion (`app/observe/entities/route_panels.go`, `database_panels.go` and the telemetry
  scope check).
- The controlplane is one compose service; it no longer deploys itself blue-green. An upgrade is
  `docker compose pull && docker compose up -d`; migrations already run at start.
- kalzone-infra stays private and keeps only the user's own server: Porkbun DNS, its `.env`,
  backups and the conversion runbook.

### 5.3 Small-server defaults

- Tracing (Tempo and the collector) sits behind a compose profile, off by default.
- MySQL gets small-server settings: buffer pool about 256 MB, performance_schema limited to what
  the database charts read, 512 MB limit. Prometheus retention and limit are trimmed.
- Target: Kalzone's own containers use about 1.2 GB (1.75 GB measured on the user's VPS on
  2026-12-09, against 3.4 GB of limits).
- Off unless configured: the demo team, the Discord webhook, Plateful's internal entrypoints,
  the protected MySQL accounts list.

### 5.4 First start and setup

- Local accounts (PR #82) land first.
- At start the controlplane checks the domain with an HTTP request through Traefik:
  `kalzone.<domain>` and a random `<x>.<domain>` must reach this instance. When they do not, it
  logs the DNS record to add.
- While there is no owner, the login page shows the command that prints the setup link:
  `docker compose exec controlplane controlplane setup-link`.
- The setup page has three steps: you (username, password), registry (Docker Hub by default, a
  host field for others; username and access token checked against the registry on the spot,
  stored encrypted with secretbox, changeable later through Claude; on a fresh install this
  replaces `PLATFORM_REGISTRY_USERNAME` and `_TOKEN`), and the `claude mcp add` command.
- A service without hosts gets `<app>.<domain>` in prod and `<app>-dev.<domain>` in dev.
  Explicit hosts still win.

### 5.5 Builds from the template

- New public template repo `klzn-labs/kalzone-template`: `.github/workflows/kalzone.yml`, which
  calls `klzn-labs/kalzone-actions/.github/workflows/build.yml`, and a `CLAUDE.md` with the app
  contract (listen on `$PORT`, answer `/healthz`, read `PLATFORM_DB_*`, the OTEL variables).
  Claude writes the Dockerfile for the app's language.
- `build.yml` gains a push-started mode. With no `release_id`, it first calls
  `POST /api/v1/releases/builds` with its GitHub OIDC token. Kalzone matches the token's
  `repository` to a registered service, pins the token's `repository_id` on first use and refuses
  a different one later, creates the release, and answers the release id, the image reference
  and the previous release's commit. The rest is today's handover: `started`,
  `registry-credentials`, `built`, `failed`. The workflow checks out full history and reports the
  commits since the previous release, so the changelog needs no GitHub API.
- The repo needs one variable, `KALZONE_URL`, which Claude sets with `gh variable set`. No
  secrets go in the repo.
- Kalzone cannot start a build on its own: Claude pushes or runs `gh workflow run`. The
  onboarding pull request tool works only with a GitHub App; without one, Claude opens the pull
  request with `gh`.
- The App-dispatched build path stays for instances that configure an App, the user's included.

### 5.6 One owner

- A fresh install has one team, `default`. While exactly one team exists the UI shows no Teams
  navigation, no team column or filter on Services and no team pickers, and the API and MCP
  default `team` to the token's only team. All of it returns once a second team exists.

### 5.7 Converting platform.kalz.one

A runbook in kalzone-infra, carried out by Claude in a planned window:

1. Back up every schema (mysqldump), every data volume (tar) and `/opt/plateful`.
2. Pre-seed `kalzone-secrets` from the tfvars, the secrets key above all (stored secrets are
   unreadable without it). Write `.env`: `KALZONE_DOMAIN=kalz.one`,
   `KALZONE_HOST=platform.kalz.one`, the GitHub sign-in and App settings, the alert webhook.
3. Stop the old stack, copy the data into the new volumes (the old ones stay as they are), move
   the deployctl state to the new root, `docker compose up -d`.
4. The agent finds the drift and redeploys every service onto the `kalzone` network; every host
   is checked.
5. Rollback: `docker compose down`, then start the old `plateful` project.

Afterwards Kalzone's release workflow publishes the images and updates this server over SSH with
`docker compose pull && docker compose up -d` at the merged commit. Terraform keeps only DNS.

## 6. Order of work

One pull request each, layered commits, its own implementation plan:

1. Rebase and merge #82, local accounts.
2. Packaging: deployctl and the stack move here, names become settings, `prepare` and `init`,
   `install/compose.yml`, the release workflow publishes versioned images.
3. Small-server defaults.
4. First start: the domain check, the setup-link hint, the registry step, default hosts, the
   shared private repo.
5. Template builds: push-started releases over OIDC, the changelog from the workflow,
   `build.yml`, the template repo.
6. One-owner UI.
7. The Claude path: kalzone-skill public with install and new-app flows, README quick start,
   kalz.one landing copy.
8. Convert platform.kalz.one.

Screens that change (the setup page, the one-owner UI) get mockups first.

## 7. Testing

- A CI end-to-end job: `docker compose up` with `KALZONE_DOMAIN=localtest.me` and HTTPS off
  (a test-only setting), setup completed over HTTP, a public sample image registered with
  `registerRelease`, deployed, and its host answering.
- Integration tests on the existing MySQL suite: `prepare` and `init` run twice without change,
  OIDC repository matching and `repository_id` pinning, default hosts, the one-team UI.
- A throwaway repo from the template builds and deploys on the converted platform.kalz.one.
- The converted platform.kalz.one: every service host answers, Grafana loads, a deploy and a
  rollback run, the existing MCP token still works.
