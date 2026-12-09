# Self-hosted packaging Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A fresh Linux host with Docker runs the whole Kalzone stack from `install/compose.yml` with one setting, `KALZONE_DOMAIN`, and deploys an app through it.

**Architecture:** Two one-shot containers run before the stack: `prepare` (the controlplane binary's new subcommand, as root) generates missing secrets, hands each container its own secret files and renders the stack's config files under `KALZONE_ROOT`; `init` (a `mysql:8.0` container) runs today's MySQL bootstrap SQL. deployctl and the stack files are copied from kalzone-infra into this repo; the agent image ships deployctl. The live server (kalzone-infra, `platform-*` images, `release.yml`) is not touched.

**Tech Stack:** Go 1.26 (module `github.com/klzn-labs/kalzone`), `embed`, `text/template`, Docker Compose v2 (≥ 2.24), bash, GitHub Actions.

**Spec:** `docs/superpowers/specs/2026-12-09-self-hosted-design.md`, section 5.2 and step 2 of section 6.

**Prerequisite:** step 1 is done: PR #82 (local accounts) is merged into `main` and this branch is rebased onto it. Task 8's end-to-end test needs its `setup-link` subcommand and `/join/<token>` page.

**Source of the copied files:** kalzone-infra `origin/main` at `c44f29c`. Copy from that commit, not from the local checkout (it sits on `self-healing-platform`): `git -C ../kalzone-infra archive c44f29c deployctl stack | tar -x -C <tmp>`.

## Global Constraints

- No comments in any file: Go, YAML, shell, Dockerfile, compose, templates. Names and tests carry the meaning.
- Function bodies at most 20 lines, at most 2 levels of control-flow nesting, in Go and in shell.
- Defaults: root `/opt/kalzone`, compose project and network `kalzone`, console host `kalzone.<domain>`, Grafana admin user `admin`.
- Images: `adrianozdp/kalzone-controlplane`, `adrianozdp/kalzone-agent`, `adrianozdp/kalzone-queued`, tag `${KALZONE_VERSION:-edge}`.
- `KALZONE_DOMAIN` missing stops compose with: `add KALZONE_DOMAIN=example.com to .env next to compose.yml`.
- The live server keeps working with no change: `release.yml`, the `platform-*` images and kalzone-infra stay as they are; changes that reach the live controlplane or agent must behave exactly as before when their current env is set.
- Container users: controlplane 10001, queued 10002, Grafana 472, MySQL 999, mysqld-exporter 65534, everything else root.
- Commits as the user, no co-author line; the branch is rewritten into layered commits with the `layered-commits` skill before the PR.

## Review Focus

- A root prepared by an earlier version, missing a secret added later: the new one is generated, every existing one is kept byte for byte (Task 5 test).
- `KALZONE_DOMAIN` typed as `https://Example.com/` or `example.com.`: refused with a message that shows the expected form (Task 4 test).
- `docker compose up -d` run again, or the host rebooted: `prepare` and `init` run again and change nothing, MySQL keeps its data, existing secrets still match the database (Task 5 test, Task 7 test, Task 8 second `up`).
- A container reading a secret it was not handed: each consumer's directory is owned by that consumer and mode 0700, files 0400 (Task 5 test; Task 8 proves every container starts).
- `KALZONE_HTTPS=off`: the console and app routes sit on entrypoint `web` with no TLS, and `base_url` is `http://` (Task 1, Task 4 and Task 5 tests).

---

### Task 1: Agent and queue gateway read secrets from files; agent defaults and plain-HTTP routes

**Files:**
- Create: `internal/envfile/envfile.go`, `internal/envfile/envfile_test.go`
- Modify: `internal/agent/config.go`, `internal/agent/config_test.go`, `internal/agent/deployctl/deployctl.go`, `internal/agent/deployctl/files.go`, `internal/agent/deployctl/deployctl_test.go`, `internal/queued/config.go`, `internal/queued/config_test.go`

**Interfaces:**
- Produces: `envfile.Get(name string) (string, error)`; `agent.Config.HTTPS bool`; env `AGENT_TOKEN_FILE`, `AGENT_HTTPS`, `QUEUED_TOKEN_FILE`, `QUEUED_NATS_PASSWORD_FILE` (used by Task 8's compose file).

- [ ] **Step 1: Write the failing tests**

`internal/envfile/envfile_test.go`:
- `Test_Get_PrefersTheVariable`: `X=a`, `X_FILE=<file with "b">` → `"a"`.
- `Test_Get_ReadsTheFileWithoutItsTrailingNewline`: `X_FILE=<file with "secret\n">` → `"secret"`.
- `Test_Get_IsEmptyWhenNeitherIsSet` → `""`, nil.
- `Test_Get_FailsWhenTheFileIsMissing`: error contains `X_FILE`.

`internal/agent/config_test.go`:
- `Test_LoadConfig_ReadsTheTokenFromAFile`: only `AGENT_TOKEN_FILE` set → `cfg.Token == "from-file"`.
- `Test_LoadConfig_DefaultsToTheComposeInstall`: → `Root == "/opt/kalzone"`, `Deployctl == "/usr/local/bin/deployctl"`, `HTTPS == true`.
- `Test_LoadConfig_TurnsHTTPSOff`: `AGENT_HTTPS=off` → `HTTPS == false`; `AGENT_HTTPS=maybe` → error containing `AGENT_HTTPS`.

`internal/agent/deployctl/deployctl_test.go` (where the written `stack/deploy/<name>.yml` is already asserted):
- `Test_Apply_RoutesOverPlainHTTPWhenHTTPSIsOff`: runner with `HTTPS: false` writes `entrypoint: web` and no `tls` line.
- The existing websecure assertion keeps passing with `HTTPS: true`.

`internal/queued/config_test.go`:
- `Test_LoadConfig_ReadsTokenAndNATSPasswordFromFiles`.

- [ ] **Step 2: Run them and see them fail**

Run: `go test ./internal/envfile/ ./internal/agent/... ./internal/queued/ -run 'File|Compose|HTTPS|PlainHTTP'`
Expected: FAIL (package `envfile` missing, fields missing).

- [ ] **Step 3: Implement**

- `envfile.Get`: `os.Getenv(name)` if non-empty, else read `os.Getenv(name+"_FILE")` when set, trimming one trailing `"\n"`; wrap read errors with the `_FILE` name.
- `agent.LoadConfig`: token through `envfile.Get("AGENT_TOKEN")`; defaults `/opt/kalzone` and `/usr/local/bin/deployctl`; `AGENT_HTTPS` accepts `on`/`off`/`true`/`false`, empty means on.
- `deployctl.Runner` gains `HTTPS bool`, copied from the config next to `InternalEntrypoints`; `serviceDefinition(w agentapi.Workload, internalEntrypoints map[string]string, https bool)`: public hosts get `"websecure", rule, true` when `https`, else `"web", rule, false`.
- `queued.LoadConfig`: `Token` and `NATSPassword` through `envfile.Get`.

- [ ] **Step 4: Run the packages**

Run: `go test ./internal/envfile/ ./internal/agent/... ./internal/queued/`
Expected: PASS.

- [ ] **Step 5: Commit**

`git commit -m "Read agent and queue gateway secrets from files and route plain HTTP when asked"`

---

### Task 2: Charts and the telemetry scope match both stack names

The compose install names its containers `kalzone-traefik-1` and `kalzone-mysql-1`; the live server has `plateful-…`. Both must work until the conversion.

**Files:**
- Modify: `app/observe/entities/route_panels.go`, `app/observe/entities/database_panels.go`, `app/observe/entities/health_queries.go`, `app/observe/entities/scope.go`
- Test: `app/observe/entities/route_panels_test.go`, `dashboard_test.go`, `scope_test.go`, `app/observe/usecases/health/health_test.go`

**Interfaces:**
- Produces: `traefikContainer` → matcher `container=~"(kalzone|plateful)-traefik-1"`; `mysqlContainer` → matcher `name=~"(kalzone|plateful)-mysql-1"`.

- [ ] **Step 1: Update the tests to the new selectors**

- `route_panels_test.go:45` expects `{container=~\"(kalzone|plateful)-traefik-1\"}`.
- `dashboard_test.go:52` expects `container_cpu_usage_seconds_total{name=~\"(kalzone|plateful)-mysql-1\"}`.
- `scope_test.go`: `Test_ScopeQuery_LetsTheSharedDatabaseContainerThrough` uses `name=~"(kalzone|plateful)-mysql-1"`; add `Test_ScopeQuery_EmptiesAnyOtherContainerRegex`: `rate(container_cpu_usage_seconds_total{name=~".+-mysql-1"}[5m])` is not let through unchanged.
- `health_test.go:70,104` keys become the new matcher text.

- [ ] **Step 2: Run and see them fail**

Run: `go test ./app/observe/...`
Expected: FAIL on the four assertions above.

- [ ] **Step 3: Implement**

The constants become the regex pattern; queries use `=~`; `scope.go:112` lets a matcher through only when `m.Type == labels.MatchRegexp && m.Value == mysqlContainer` (exact pattern, nothing broader).

- [ ] **Step 4: Run**

Run: `go test ./app/observe/...`
Expected: PASS.

- [ ] **Step 5: Commit**

`git commit -m "Match the Traefik and MySQL containers of either stack name"`

---

### Task 3: deployctl lives in this repo and the agent image ships it

**Files:**
- Create: `cmd/deployctl/{main,cli,image,wire}.go` and their tests, from kalzone-infra `deployctl/*.go`; `internal/deployctl/<pkg>/…` for each of `analysis atomicfile clock deploy grafana pushgw ready record remove retention router runtime service smoke state traffic`, with tests
- Modify: `go.mod`, `go.sum`, `scripts/build-binaries.sh`, `Dockerfile`

**Interfaces:**
- Produces: binary `/usr/local/bin/deployctl` in the `agent` image; `runtime.Compose{File, WorkerFile string; Project, Network string; Out io.Writer}`; stack env key `STACK_NAME` (default `kalzone`) read by `cmd/deployctl/wire.go`.

- [ ] **Step 1: Copy and re-path**

Copy the files; replace the import prefix `github.com/klzn-labs/kalzone-infra/deployctl/internal/` with `github.com/klzn-labs/kalzone/internal/deployctl/`; `go mod tidy` (adds `github.com/joho/godotenv`).

- [ ] **Step 2: Run the copied tests as they are**

Run: `go test ./cmd/deployctl/ ./internal/deployctl/...`
Expected: PASS, same count as `make test` in kalzone-infra.

- [ ] **Step 3: Write the failing tests for the names**

- `internal/deployctl/runtime`: `Test_Up_NamesTheProjectAfterTheStack`: `Compose{Project: "kalzone"}` runs `docker compose … -p kalzone-api-dev-blue`; `Test_Address_ReadsTheStackNetwork`: the inspect template names `Network`.
- `cmd/deployctl`: `Test_ParseDeploy_DefaultsTheRootToOptKalzone`; `Test_NewRuntime_TakesTheStackNameFromTheEnv` (`STACK_NAME` empty → `kalzone`, `plateful` → `plateful`).

- [ ] **Step 4: Run and see them fail**

Run: `go test ./cmd/deployctl/ ./internal/deployctl/runtime/`
Expected: FAIL.

- [ ] **Step 5: Implement**

`compose.go:40` uses `c.Project + "-"`; `compose.go:80` uses `c.Network`; `wire.go` `newRuntime(opts, env)` sets both from `setting(env, "STACK_NAME", "kalzone")`; `-root` defaults to `/opt/kalzone` in both flag sets. `scripts/build-binaries.sh` builds `./cmd/deployctl` into `$out/deployctl`; the `agent` stage of `Dockerfile` copies it to `/usr/local/bin/deployctl`.

- [ ] **Step 6: Run everything and build the image**

Run: `make lint && go test ./cmd/deployctl/ ./internal/deployctl/... && docker build --target agent -t kalzone-agent:test . && docker run --rm --entrypoint deployctl kalzone-agent:test`
Expected: tests PASS; the last command prints deployctl's usage and exits non-zero.

- [ ] **Step 7: Commit**

`git commit -m "Bring deployctl into the repo and ship it in the agent image"`

---

### Task 4: The stack files and their rendering

**Files:**
- Create: `install/stack/…` (copied, then edited as below), `install/install.go`, `install/settings.go`, `install/render.go`, `install/settings_test.go`, `install/render_test.go`

**Interfaces:**
- Produces:
  - `type Settings struct { Domain, Host string; HTTPS bool; ACMEEmail, AlertWebhook string }`
  - `func SettingsFromEnv(getenv func(string) string) (Settings, error)` — reads `KALZONE_DOMAIN`, `KALZONE_HOST`, `KALZONE_HTTPS`, `KALZONE_ACME_EMAIL`, `KALZONE_ALERT_WEBHOOK`.
  - `func (s Settings) BaseURL() string`
  - `type Owner func(path string, uid, gid int) error`
  - `func Render(root string, s Settings, chown Owner) error`
  - `//go:embed all:stack` and `//go:embed all:secrets` in `install/install.go`: `stack/` is rendered by `Render`, `secrets/` (templates that carry secrets) only by Task 5's `HandOut`.

**What `install/stack/` holds** (from kalzone-infra `stack/` at `c44f29c`):
- Copied as they are: `prometheus/prometheus.yml`, `loki/loki.yml`, `tempo/tempo.yml`, `otel-collector/config.yml`, `grafana/dashboards/*.json`, `grafana/provisioning/dashboards/dashboards.yml`, `grafana/provisioning/alerting/templates.yml`.
- Copied with `plateful` → `kalzone`: `compose.app.yml`, `compose.worker.yml` (labels `kalzone.service`, `kalzone.colour`, `kalzone.version`; network `kalzone`), `alloy/config.alloy` (`__meta_docker_container_label_kalzone_service`, `…_kalzone_colour`, `{container="kalzone-traefik-1"}`).
- `grafana/provisioning/alerting/rules.yml` without the `plateful` group (signups).
- `grafana/provisioning/datasources/datasources.yml` with the Loki header `Bearer $__file{/run/secrets/kalzone/telemetry_all_token}`.
- New templates: `traefik/traefik.yml.tmpl` (today's `compose.edge.yml` flags as a static config file, without the `backend`/`backend-dev` entrypoints and the `grafana.<domain>` redirect; with HTTPS: `web` redirects to `websecure`, resolver `le` with HTTP-01 and `email` only when set; without: no redirect, no resolver); `dynamic/controlplane.yml.tmpl` (router `controlplane`, rule ``Host(`{{.Host}}`) && !Path(`/metrics`)``, service `http://controlplane:8080`, entrypoint and TLS as in Task 1); `grafana/grafana.ini.tmpl` (`[server] root_url = {{.BaseURL}}/grafana/`, `serve_from_sub_path = true`); `grafana/provisioning/alerting/contact-points.yml.tmpl` (today's file without `plateful-signups`, the URL inline).
- Under `install/secrets/` instead, for Task 5: `nats.conf.tmpl` (today's `nats/nats.conf` with `server_name: kalzone` and the password inline as `{{.NATS}}`) and `my.cnf.tmpl` (`[client]`, `user=exporter`, `password={{.Exporter}}`).
- Not copied: the four `compose.{edge,obs,data,platform}.yml`, `deploy/controlplane.yml`, `scripts/`, `mysql/protected-accounts`, `traefik/dynamic/grafana.yml`, `grafana/jwt-keys.json` (Task 5 generates it from the install's own key; Grafana's `jwk_set_url` accepts only https, so it stays a file).

- [ ] **Step 1: Write the failing tests**

`settings_test.go`:
- `Test_SettingsFromEnv_DefaultsTheConsoleHost`: `KALZONE_DOMAIN=example.com` → `Host == "kalzone.example.com"`, `HTTPS == true`, `BaseURL() == "https://kalzone.example.com"`.
- `Test_SettingsFromEnv_RefusesADomainThatIsNotABareName`: `https://example.com`, `example.com/`, `Example.com`, `example.com.`, `localhost`, `""` → each errors with `KALZONE_DOMAIN must be a domain name like example.com`.
- `Test_SettingsFromEnv_TakesAnExplicitHostAndHTTPOff`: `KALZONE_HOST=platform.kalz.one`, `KALZONE_HTTPS=off`.

`render_test.go`:
- `Test_Render_WritesTheConsoleRoute`: `<root>/dynamic/controlplane.yml` routes ``Host(`kalzone.example.com`)`` on `websecure` with `certResolver: le`; with HTTPS off, on `web` with no `tls`.
- `Test_Render_WritesTraefikWithoutACMEWhenHTTPSIsOff`: no `certificatesResolvers`, no redirection.
- `Test_Render_LeavesContactPointsOutWithoutAWebhook`; with one, the file exists, mode 0400, uid 472, and holds the URL.
- `Test_Render_CopiesEveryStackFile`: every non-template file in the embed exists under `<root>/stack/` with the same bytes; no `.tmpl` name and no `plateful` string anywhere under `<root>/stack` or `<root>/dynamic`.
- `Test_Render_CreatesTheRootLayout`: `stack config secrets dynamic state` exist.

- [ ] **Step 2: Run and see them fail**

Run: `go test ./install/ -run 'Settings|Render'`
Expected: FAIL.

- [ ] **Step 3: Implement**

`Render` walks the embedded `stack`, copies plain files to `<root>/stack/<path>` (0644), executes `*.tmpl` with `Settings` and drops the suffix; `dynamic/controlplane.yml.tmpl` goes to `<root>/dynamic/controlplane.yml`; the contact points file is skipped when `AlertWebhook == ""` and is otherwise written 0400 for uid 472.

- [ ] **Step 4: Run**

Run: `go test ./install/`
Expected: PASS.

- [ ] **Step 5: Commit**

`git commit -m "Render the compose install's stack files from embedded templates"`

---

### Task 5: Secrets: generate what is missing and hand each container its own

**Files:**
- Create: `install/secrets.go`, `install/handout.go`, `install/secrets_test.go`, `install/handout_test.go`

**Interfaces:**
- Consumes: `Settings`, `Owner` and the `secrets/` embed from Task 4; `proxy.NewSigner(config.Config)` and `Signer.KeySet()` from `app/observe/handlers/proxy/assertion.go`.
- Produces:
  - `type Secrets struct { MySQLRoot, PlatformDB, Provisioner, Exporter, NATS, SecretsKey, GrafanaAdmin, GrafanaJWTKey, AgentToken, QueuesToken, TelemetryKey, TelemetryAllToken string }`
  - `func EnsureSecrets(dir string) (Secrets, error)` — `dir` is `<root>/secrets/platform/source`; file names `mysql_root_password platform_db_password provisioner_password exporter_password nats_password secrets_key grafana_admin_password grafana_jwt_key agent_token queues_token telemetry_key telemetry_all_token`.
  - `func HandOut(root string, s Settings, sec Secrets, chown Owner) error`

- [ ] **Step 1: Write the failing tests**

`secrets_test.go`:
- `Test_EnsureSecrets_GeneratesEveryOneOnAnEmptyDirectory`: 12 files, mode 0600, dir 0700; passwords and tokens are 43 chars of `[A-Za-z0-9_-]`; `SecretsKey` base64-decodes to 32 bytes; `proxy.NewSigner(config.Config{Grafana: config.Grafana{JWTKey: sec.GrafanaJWTKey}})` succeeds.
- `Test_EnsureSecrets_KeepsWhatIsThere`: second call returns identical `Secrets` and leaves mtimes unchanged.
- `Test_EnsureSecrets_FillsInOnlyTheMissingOne`: delete `queues_token`, pre-seed `secrets_key` with a known value → `secrets_key` kept exactly, `queues_token` new, the other ten unchanged.

`handout_test.go` (with a recording `Owner`):
- `Test_HandOut_GivesEachContainerOnlyItsFiles`: exactly these paths under `<root>/secrets/platform/`:
  - `mysql/root_password` (uid 999)
  - `init/{root_password,platform_db_password,provisioner_password,exporter_password}` (0)
  - `exporter/my.cnf` (65534), `[client]` with `user=exporter` and the password
  - `nats/nats.conf` (0), the stack's NATS config with the password inline
  - `grafana/{admin_password,telemetry_all_token,jwt-keys.json}` (472), `jwt-keys.json` being `Signer.KeySet()` of the generated key as JSON
  - `controlplane/config.yml` (10001)
  - `agent/token` (0)
  - `queued/{token,nats_password}` (10002)
  Each directory 0700 and each file 0400, owned by that uid.
- `Test_HandOut_WritesTheControlplaneSettings`: `config.yml` unmarshalled into `config.Config` via viper gives `BaseURL == "https://kalzone.example.com"`, `AllowedDomains == ["example.com"]`, `DB.DSN == "platform:<pw>@tcp(mysql:3306)/platform"`, `Databases.AdminDSN == "kalzone_provisioner:<pw>@tcp(mysql:3306)/"`, `Grafana.URL == "http://grafana:3000/grafana"`, `Grafana.AdminUser == "admin"`, and the secrets key, JWT key, agent token, queues token, telemetry key and token; with `HTTPS: false`, `BaseURL` starts with `http://`.
- `Test_HandOut_WritesDeployctlsStackEnv`: `<root>/stack/.env` (0600, uid 0) holds `GRAFANA_URL=http://127.0.0.1:3000/grafana`, `GRAFANA_ADMIN_USER=admin`, `GRAFANA_ADMIN_PASSWORD`, `DOMAIN`, `PLATFORM_HOST`, `STACK_NAME=kalzone`.
- `Test_HandOut_RewritesFilesSoASettingsChangeReachesThem`: a second call with another host changes `config.yml`.

- [ ] **Step 2: Run and see them fail**

Run: `go test ./install/`
Expected: FAIL (package missing).

- [ ] **Step 3: Implement**

Passwords and tokens: 32 bytes from `crypto/rand`, `base64.RawURLEncoding`. `SecretsKey`: 32 bytes, `base64.StdEncoding`. `GrafanaJWTKey`: `ed25519.GenerateKey`, `x509.MarshalPKCS8PrivateKey`, PEM type `PRIVATE KEY`, then `base64.StdEncoding`. Writes go through a temp file and rename. `config.yml` is built from a struct with `yaml` tags matching the `mapstructure` keys in `pkg/config/config.go`. `nats.conf` and `my.cnf` are executed from the `secrets/` embed with `Secrets` as data.

- [ ] **Step 4: Run**

Run: `go test ./install/`
Expected: PASS.

- [ ] **Step 5: Commit**

`git commit -m "Generate missing install secrets and hand each container its own"`

---

### Task 6: `controlplane prepare`

**Files:**
- Create: `cmd/controlplane/prepare.go`, `cmd/controlplane/prepare_test.go`
- Modify: `cmd/controlplane/main.go`

**Interfaces:**
- Consumes: `install.SettingsFromEnv`, `install.EnsureSecrets`, `install.HandOut`, `install.Render`.
- Produces: `controlplane prepare` (exit 0 on success, 1 with the error on stderr); env `KALZONE_ROOT` (default `/opt/kalzone`); used by Task 8.

- [ ] **Step 1: Write the failing tests**

- `Test_RunPrepare_PreparesAnEmptyRoot`: temp root, `KALZONE_DOMAIN=example.com`, no-op owner → exit 0; stdout `prepared /tmp/… for https://kalzone.example.com`; `stack/.env`, `dynamic/controlplane.yml`, `secrets/platform/controlplane/config.yml` exist.
- `Test_RunPrepare_IsIdempotent`: two runs → identical bytes for every file under `secrets/platform/source`.
- `Test_RunPrepare_ExplainsAMissingDomain`: exit 1, stderr contains `KALZONE_DOMAIN`.

- [ ] **Step 2: Run and see them fail**

Run: `go test ./cmd/controlplane/ -run Prepare`
Expected: FAIL.

- [ ] **Step 3: Implement**

`runPrepare(args []string, getenv func(string) string, chown install.Owner, stdout, stderr io.Writer) int`; `main.go` dispatches `prepare` before `setup-link`, passing `os.Getenv` and `os.Lchown`. It needs no database and starts no fx app.

- [ ] **Step 4: Run**

Run: `go test ./cmd/controlplane/`
Expected: PASS.

- [ ] **Step 5: Commit**

`git commit -m "Prepare a compose install's root with controlplane prepare"`

---

### Task 7: MySQL bootstrap for the compose install

**Files:**
- Create: `install/stack/scripts/init.sh`, `install/test/provisioner.sh`
- Modify: `Makefile` (target `test-install`)

**Interfaces:**
- Consumes: `/run/secrets/kalzone/{root_password,platform_db_password,provisioner_password,exporter_password}` (Task 5's `init/` directory mounted there), env `MYSQL_HOST=mysql`.
- Produces: `bash /opt/kalzone/stack/scripts/init.sh` as the `init` service's command (Task 8). Rendered to `<root>/stack/scripts/init.sh` by Task 4's `Render` because it lives under `install/stack/`.

- [ ] **Step 1: Port the test first**

Copy kalzone-infra `test/provisioner.sh` to `install/test/provisioner.sh`. Change `run_ensure` to source `install/stack/scripts/init.sh` and write the provisioner password to a `SECRETS_DIR` it points the script at, instead of `stack/.env`; keep every assertion.

- [ ] **Step 2: Run and see it fail**

Run: `make test-install`
Expected: FAIL (`init.sh` missing).

- [ ] **Step 3: Write `init.sh`**

Take from kalzone-infra `stack/scripts/up.sh` the functions `ensure_exporter_user`, `ensure_platform_database`, `protect_listed_accounts`, `ensure_provisioner_user`, `lock_provisioner`, `disconnect_provisioner`, `unmanaged_schemas`, `regrant_provisioner`, `fence_app_schemas`, `revoke_fenced_grants`, `unlock_provisioner`, with their SQL unchanged. Replace `compose exec -T [-e K=V…] mysql sh -s` with a local `in_mysql [K=V…]` that runs `env K=V… sh -s` (the `mysql` client inside reaches the server through `MYSQL_HOST`). Replace `stack_value NAME` with `secret name` reading `${SECRETS_DIR:-/run/secrets/kalzone}/<name>`, and export `MYSQL_ROOT_PASSWORD` from `root_password` at the start. `protected_account_hexes` reads `${PROTECTED_ACCOUNTS:-}` and yields `'x'` when the file is absent. `main` runs the three `ensure_*` steps; the file only runs `main` when executed, not when sourced.

- [ ] **Step 4: Run**

Run: `make test-install`
Expected: PASS, every case of the ported test.

- [ ] **Step 5: Commit**

`git commit -m "Bootstrap MySQL users and schema fencing from an init container"`

---

### Task 8: `install/compose.yml` and an end-to-end CI job

**Files:**
- Create: `install/compose.yml`, `install/test/e2e.sh`, `.github/workflows/install.yml`
- Modify: `Makefile` (target `e2e-install`), `Dockerfile` (nothing else needed if Task 3 is in; `prepare` runs with `user: "0"` in compose)

**Interfaces:**
- Consumes: everything above.
- Produces: the file people download.

**`install/compose.yml`:**
- `name: kalzone`; network `kalzone` with `name: kalzone`. `<root>` below stands for `${KALZONE_ROOT:-/opt/kalzone}`, written out in full each time and mounted at the same path inside the container.
- `prepare`: image `adrianozdp/kalzone-controlplane:${KALZONE_VERSION:-edge}`, `command: [prepare]`, `user: "0"`, env `KALZONE_DOMAIN: ${KALZONE_DOMAIN:?add KALZONE_DOMAIN=example.com to .env next to compose.yml}` plus `KALZONE_HOST`, `KALZONE_HTTPS`, `KALZONE_ACME_EMAIL`, `KALZONE_ALERT_WEBHOOK`, `KALZONE_ROOT`; `restart: "no"`.
- `mysql`: `mysql:8.0`, today's command flags (`--innodb-buffer-pool-size=384M --max-connections=150`) and no `MYSQL_DATABASE`/`MYSQL_USER`, `MYSQL_ROOT_PASSWORD_FILE=/run/secrets/kalzone/root_password` from `secrets/platform/mysql`, healthcheck `mysqladmin ping -h 127.0.0.1 --silent`, depends on `prepare` completed.
- `init`: `mysql:8.0`, `entrypoint: [bash, <root>/stack/scripts/init.sh]`, `MYSQL_HOST=mysql`, `secrets/platform/init` at `/run/secrets/kalzone`, depends on `mysql` healthy; `restart: "no"`.
- `mysqld-exporter`: today's flags plus `--config.my-cnf=/run/secrets/kalzone/my.cnf`; depends on `init` completed.
- `nats`: `-c /run/secrets/kalzone/nats.conf` from `secrets/platform/nats`. `nats-exporter`, `prometheus`, `loki`, `alloy`, `tempo`, `otel-collector`, `pushgateway`, `cadvisor`, `node-exporter`: as in `compose.obs.yml`/`compose.data.yml`, config paths under `<root>/stack/…`, no `*_CONFIG_HASH` vars.
- `traefik`: `--configFile=<root>/stack/traefik/traefik.yml`; ports `80:80`, `443:443`, `127.0.0.1:8083:8083`; dynamic dir `<root>/dynamic`; volume `letsencrypt`.
- `grafana`: `GF_PATHS_CONFIG=<root>/stack/grafana/grafana.ini`, `GF_SECURITY_ADMIN_PASSWORD__FILE`, the JWT settings from `compose.obs.yml` with `GF_AUTH_JWT_JWK_SET_FILE=/run/secrets/kalzone/jwt-keys.json`, provisioning and dashboards from `<root>/stack/grafana`, `secrets/platform/grafana` at `/run/secrets/kalzone`; `127.0.0.1:3000:3000`.
- `controlplane`: `PLATFORM_PATH=/run/secrets/kalzone` from `secrets/platform/controlplane`; `127.0.0.1:8095:8080`; depends on `init` completed.
- `agent`: `network_mode: host`, `AGENT_PLATFORM_URL=http://127.0.0.1:8095`, `AGENT_TOKEN_FILE=/run/secrets/kalzone/token`, `AGENT_ROOT=<root>`, `AGENT_HTTPS=${KALZONE_HTTPS:-on}`, docker socket, root at the same path, `secrets/platform/agent`.
- `queued`: `QUEUED_PLATFORM_URL=http://controlplane:8080`, `QUEUED_TOKEN_FILE`, `QUEUED_NATS_PASSWORD_FILE`, NATS user `queued`, today's adaptive settings.
- Every long-running service: `restart: unless-stopped` and today's `mem_limit`.

- [ ] **Step 1: Write `install/test/e2e.sh` first**

With `KALZONE_ROOT=$(mktemp -d)`, `KALZONE_DOMAIN=localtest.me`, `KALZONE_HTTPS=off`, `KALZONE_VERSION=ci`:
1. `docker compose up` without `KALZONE_DOMAIN` fails and prints `add KALZONE_DOMAIN=example.com`.
2. `docker compose up -d`, then poll `curl -fsS -H 'Host: kalzone.localtest.me' http://127.0.0.1/healthz` until 200 (3 min limit).
3. `docker compose exec -T controlplane controlplane setup-link` prints `http://kalzone.localtest.me/join/…`; POST the join form (`username=owner`, `password`/`confirm` = 16 chars, `bypass=on`, `Origin: http://kalzone.localtest.me`); read the agent token from the page.
4. With the token on `/api/v1`: `createService` `whoami`; `patchConfig` for `dev` with host `whoami-dev.localtest.me`, port 80, health path `/`; `registerRelease` of `traefik/whoami:v1.10`; `createDeployment` to `dev` with `?wait=120s` ends `succeeded`.
5. `curl -H 'Host: whoami-dev.localtest.me' http://127.0.0.1/` answers 200 with `Hostname:`.
6. `docker compose up -d` again; the sha256 of every file under `$KALZONE_ROOT/secrets/platform/source` is unchanged, `/healthz` answers, the whoami route still answers.
7. On failure, dump `docker compose logs`; always `docker compose down -v` and remove the root.

- [ ] **Step 2: Run and see it fail**

Run: `make e2e-install` (builds `adrianozdp/kalzone-{controlplane,agent,queued}:ci` from the `Dockerfile`, then runs the script)
Expected: FAIL at step 1 (no `install/compose.yml`).

- [ ] **Step 3: Write `install/compose.yml`** as specified above.

- [ ] **Step 4: Run until it passes**

Run: `make e2e-install`
Expected: PASS, all seven checks.

- [ ] **Step 5: Add `.github/workflows/install.yml`**

On `pull_request` and `push` to `main`: checkout, `make test-install`, `make e2e-install`.

- [ ] **Step 6: Commit**

`git commit -m "Run Kalzone from one compose file and test it end to end in CI"`

---

### Task 9: Publish the images and the compose file

**Files:**
- Create: `.github/workflows/publish.yml`, `docs/self-hosting.md`
- Modify: `README.md` (quick start), `docs/development.md` (where `install/` and `deployctl` live now)

**Interfaces:**
- Consumes: repo secrets `DOCKER_USERNAME`, `DOCKER_PASSWORD` (already used by `release.yml`).
- Produces: `adrianozdp/kalzone-{controlplane,agent,queued}` tags `edge` and `<sha>` on every push to `main`; `X.Y.Z`, `X.Y`, `latest` on a `vX.Y.Z` tag; a GitHub release for the tag with the asset `compose.yml`, which is `install/compose.yml` with `${KALZONE_VERSION:-edge}` replaced by `${KALZONE_VERSION:-X.Y.Z}`.

- [ ] **Step 1: Write the workflow**

Reuse `scripts/build-binaries.sh` and the `prebuilt` Docker stage like `release.yml` does; push the three images; on tags, `sed` the version into a copy of `install/compose.yml` and `gh release create vX.Y.Z compose.yml --generate-notes`.

- [ ] **Step 2: Lint it**

Run: `docker run --rm -v "$PWD:/repo" -w /repo rhysd/actionlint:latest -no-color`
Expected: no findings.

- [ ] **Step 3: Write the docs**

`README.md` quick start becomes the five lines of spec 5.1 with the asset URL `https://github.com/klzn-labs/kalzone/releases/latest/download/compose.yml`; the MySQL-container quick start moves to `docs/development.md`. `docs/self-hosting.md`: what the person needs (a VPS with Docker, a domain, two DNS records), every `KALZONE_*` setting with its default, upgrading (`docker compose pull && docker compose up -d`), where things live under `KALZONE_ROOT`, trying it locally with `KALZONE_DOMAIN=localtest.me KALZONE_HTTPS=off`.

- [ ] **Step 4: Commit**

`git commit -m "Publish the Kalzone images and the compose file people download"`

---

## After the last task

- Run `make lint && make test && make test-install && make e2e-install`.
- Rewrite the branch with the `layered-commits` skill: spec and plan; agent/queued/observe changes; deployctl; the `install` package with `prepare`; `init.sh`; compose file with e2e; publishing and docs.
- Push, open the PR, merge after CI, per the user's ship rules. Tag `v0.1.0` after merge so the first `compose.yml` asset exists.

## Out of scope here (later steps of the spec)

Small-server limits and the tracing profile (step 3), the DNS self-check and registry setup step (step 4), template builds (step 5), the one-owner UI (step 6), the Claude install skill (step 7), the platform.kalz.one conversion with its own entrypoints, alert rules and `PLATFORM_STACK` leftovers (step 8). The database adoption hint in `app/database/repositories/provisioner/provisioner.go:30` still names `/opt/plateful`; it is only used on the live server until step 8.
