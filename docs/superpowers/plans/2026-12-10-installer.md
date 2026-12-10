# Kalzone Installer Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `curl -fsSL …/install.sh | sudo bash` asks a few questions, sizes Kalzone for the server, starts it and prints the setup link.

**Architecture:** `install/compose.yml` takes the size as a few `.env` variables and puts Tempo behind the `tracing` compose profile; `prepare` learns the active profiles and renders the collector, Prometheus and Grafana with or without Tempo. `install/install.sh` is a bash script whose functions are unit-tested by sourcing it; the end-to-end test installs through it.

**Tech Stack:** Go 1.26 (install package, testify), bash 4+, Docker Compose v2, GitHub Actions.

**Spec:** `docs/superpowers/specs/2026-12-10-installer-design.md`

## Global Constraints

- No comments in any file: Go, YAML, shell, Makefile, workflow. Names, tests and commit messages carry the why.
- Every function body ≤ 20 lines, at most 2 levels of control-flow nesting; bash functions too.
- Size presets, verbatim:
  - small: `KALZONE_MYSQL_BUFFER_POOL=128M`, `KALZONE_MYSQL_MEMORY=512m`, `KALZONE_METRICS_RETENTION=7d`, `KALZONE_PROMETHEUS_MEMORY=512m`
  - medium: `256M`, `768m`, `15d`, `768m` (also `compose.yml`'s defaults)
  - large: `1G`, `2g`, `30d`, `1g`, plus `COMPOSE_PROFILES=tracing`
- Memory thresholds: below 3145728 KiB → small, below 7340032 KiB → medium, else large; warn below 1887437 KiB.
- Install directory default `/opt/kalzone`; it holds `compose.yml` and `.env` and is written to `.env` as `KALZONE_ROOT`.
- `.env` is mode 600, keeps every line whose key the installer does not manage, never gets `KALZONE_VERSION`.
- The installer never prints a secret value.
- Commits authored as the user, no `Co-Authored-By` or other attribution line.
- Go tests: `go test -p 1 -count=1 ./install/... ./cmd/controlplane/...`; lint: `make lint`.

## Review Focus

1. `curl … | sudo bash`: stdin is the script itself, so a prompt that reads stdin eats the script. Prompts read `$TTY_INPUT` (default `/dev/tty`). Test in Task 2.
2. A re-run after someone edited `.env` by hand: unmanaged lines (`KALZONE_VERSION=0.1.0`, GitHub settings) survive, and a re-run with a new domain does not keep a stale `KALZONE_HOST`. Test in Task 2.
3. Port 80 or 443 held by nginx or Apache: the installer stops before `docker compose up` and names the port, but a port held by Kalzone's own Traefik (a re-run) passes. Test in Task 2.
4. Moving from large to a smaller size: `docker compose up -d` leaves a running Tempo alone, so the installer removes it when tracing is off. Test in Task 2.
5. A download cut short runs nothing: the script's only top-level call is the `main` guard on its last line. Test in Task 2.

---

### Task 1: Sizes and tracing in the compose file

**Files:**
- Modify: `install/settings.go`, `install/settings_test.go`, `install/render_test.go`, `install/compose.yml`, `docs/self-hosting.md` (settings table)
- Rename to templates: `install/stack/otel-collector/config.yml` → `config.yml.tmpl`, `install/stack/prometheus/prometheus.yml` → `prometheus.yml.tmpl`, `install/stack/grafana/provisioning/datasources/datasources.yml` → `datasources.yml.tmpl`

**Interfaces:**
- Produces: `install.Settings.Tracing bool`, read from `KALZONE_PROFILES`; compose passes `KALZONE_PROFILES: ${COMPOSE_PROFILES:-}` to `prepare`. Compose variables `KALZONE_MYSQL_BUFFER_POOL`, `KALZONE_MYSQL_MEMORY`, `KALZONE_METRICS_RETENTION`, `KALZONE_PROMETHEUS_MEMORY`, and the `tracing` profile on `tempo`. Task 2 writes exactly these names.

- [ ] **Step 1: Write the failing tests**

```go
func Test_SettingsFromEnv_TurnsTracingOnWithTheTracingProfile(t *testing.T) {
	cases := map[string]bool{"": false, "tracing": true, "debug, tracing": true, "debug,tracing": true, "tracingx": false, "debug": false}
	for profiles, want := range cases {
		s, err := install.SettingsFromEnv(envOf(map[string]string{"KALZONE_DOMAIN": "example.com", "KALZONE_PROFILES": profiles}))
		require.NoError(t, err, profiles)
		require.Equal(t, want, s.Tracing, profiles)
	}
}

func Test_Render_LeavesTempoOutWithoutTracing(t *testing.T) {
	root, _ := renderWith(t, install.Settings{Host: "h.example.com"})
	collector := read(t, root, "stack", "otel-collector", "config.yml")
	require.NotContains(t, collector, "tempo")
	require.Contains(t, collector, "exporters: [spanmetrics]")
	require.NotContains(t, read(t, root, "stack", "prometheus", "prometheus.yml"), "tempo:3200")
	datasources := read(t, root, "stack", "grafana", "provisioning", "datasources", "datasources.yml")
	require.NotContains(t, datasources, "http://tempo:3200")
	require.Contains(t, datasources, "deleteDatasources")
}

func Test_Render_SendsTracesToTempoWithTracing(t *testing.T) {
	root, _ := renderWith(t, install.Settings{Host: "h.example.com", Tracing: true})
	collector := read(t, root, "stack", "otel-collector", "config.yml")
	require.Contains(t, collector, "exporters: [otlp/tempo, spanmetrics]")
	require.Contains(t, collector, "endpoint: tempo:4317")
	require.Contains(t, read(t, root, "stack", "prometheus", "prometheus.yml"), "tempo:3200")
	datasources := read(t, root, "stack", "grafana", "provisioning", "datasources", "datasources.yml")
	require.Contains(t, datasources, "http://tempo:3200")
	require.NotContains(t, datasources, "deleteDatasources")
}
```

Both render tests also unmarshal each of the three rendered files with the YAML library already in `go.mod` and require no error.

- [ ] **Step 2: Run them to see them fail**

Run: `go test -p 1 -count=1 ./install/...` — Expected: FAIL (`Tracing` undefined).

- [ ] **Step 3: Implement**

`SettingsFromEnv` sets `Tracing` when the comma-separated `KALZONE_PROFILES`, each item trimmed of spaces, contains `tracing`. Each of the three files becomes a `.tmpl` (the renderer already strips the suffix):
- collector: the `otlp/tempo` exporter block and its place in the traces pipeline only with `.Tracing`; the pipeline line reads `exporters: [otlp/tempo, spanmetrics]` or `exporters: [spanmetrics]`.
- Prometheus: the `tempo` scrape job only with `.Tracing`.
- Grafana: the Tempo datasource and Prometheus's `exemplarTraceIdDestinations` only with `.Tracing`; without it, a top-level `deleteDatasources: [{name: Tempo, orgId: 1}]` so a Tempo datasource provisioned earlier goes away.

In `install/compose.yml`: `tempo` gets `profiles: [tracing]`; `prepare` gets `KALZONE_PROFILES: ${COMPOSE_PROFILES:-}`; MySQL's command becomes `--innodb-buffer-pool-size=${KALZONE_MYSQL_BUFFER_POOL:-256M}` and its `mem_limit` `${KALZONE_MYSQL_MEMORY:-768m}`; Prometheus's flag `--storage.tsdb.retention.time=${KALZONE_METRICS_RETENTION:-15d}` and its `mem_limit` `${KALZONE_PROMETHEUS_MEMORY:-768m}`.

In `docs/self-hosting.md`'s settings table add the four variables with their medium defaults and `COMPOSE_PROFILES` (empty; `tracing` also runs Tempo, which keeps traces 3 days and needs up to 512 MB more). Add one line under the table: after removing `tracing`, run `docker compose rm -sf tempo`. Change "fits a 4 GB VPS" to say a 2 GB VPS works with the small settings.

- [ ] **Step 4: Verify**

Run: `go test -p 1 -count=1 ./install/... ./cmd/controlplane/... && make lint` — Expected: PASS.

Run: `KALZONE_DOMAIN=example.com docker compose -f install/compose.yml config --services | grep -c '^tempo$'` — Expected: `0`; with `COMPOSE_PROFILES=tracing` added — Expected: `1`. With `KALZONE_MYSQL_MEMORY=512m` the `config` output shows MySQL's `mem_limit` as `"536870912"`.

Render once with `Tracing: true` into a temp root (a throwaway `go run` or test helper, not committed) and check the files with the real binaries: `docker run --rm -v <root>/stack:/s otel/opentelemetry-collector-contrib:0.133.0 validate --config=/s/otel-collector/config.yml` and `docker run --rm -v <root>/stack:/s --entrypoint promtool prom/prometheus:v3.5.0 check config /s/prometheus/prometheus.yml`; the same with `Tracing: false`. Expected: both valid both ways (promtool may warn about unresolvable hosts; only errors count).

- [ ] **Step 5: Commit**

```bash
git add install docs/self-hosting.md
git commit -m "Size the compose install from .env and run Tempo only with the tracing profile"
```

### Task 2: install.sh

**Files:**
- Create: `install/install.sh`, `install/test/installer.sh`
- Modify: `Makefile` (`test-install` also runs `bash install/test/installer.sh`), `.github/workflows/install.yml` (step `shellcheck install/install.sh install/test/installer.sh` before the others), `.github/workflows/publish.yml` (release job), `README.md` (quick start), `docs/self-hosting.md` (Install, Upgrade)

**Interfaces:**
- Consumes: Task 1's variable names and profile.
- Produces for Task 3: `install.sh` flags `--domain D --host H --email E --size small|medium|large --webhook URL --http --version V --dir PATH --compose-url URL --yes --help`; on success it prints a line `Create your account: <link>` when there is no owner yet, or a line `Kalzone is running: <base url>` when there is one, and exits 0; it writes `<dir>/compose.yml` and `<dir>/.env`.

Functions the unit test calls by sourcing the script (the file ends with `if [[ "${BASH_SOURCE[0]:-$0}" == "$0" ]]; then main "$@"; fi`, its only top-level command besides assignments and function definitions):
- `size_for_memory KIB` prints `small`, `medium` or `large`.
- `size_settings SIZE` prints the size's `KEY=value` lines (Global Constraints).
- `compose_url_for VERSION` prints `https://raw.githubusercontent.com/klzn-labs/kalzone/main/install/compose.yml` for `edge`, else `https://github.com/klzn-labs/kalzone/releases/download/v<VERSION>/compose.yml`.
- `valid_domain NAME` succeeds only for `^[a-z0-9-]+(\.[a-z0-9-]+)+$`, the rule `prepare` applies.
- `env_value FILE KEY` prints the key's last value in FILE, nothing when absent or the file is missing.
- `merged_env FILE` prints the new `.env`: FILE's lines whose key is not managed, in order, then the managed lines from the associative array `ANSWERS` (keys `KALZONE_DOMAIN KALZONE_HOST KALZONE_HTTPS KALZONE_ACME_EMAIL KALZONE_ALERT_WEBHOOK KALZONE_ROOT KALZONE_SIZE` plus the size's lines). An empty answer writes no line; `KALZONE_HOST` is written only when it differs from `kalzone.<domain>`; `KALZONE_HTTPS` only when `off`.
- `ask VAR PROMPT DEFAULT` reads one line from `$TTY_INPUT` (default `/dev/tty`), never stdin.
- `check_ports` dies naming the port when `ss -Hltn "sport = :80"` (or 443) lists a listener and no container named `kalzone-traefik-1` runs; skips when `ss` is missing.
- `remove_tempo_unless_tracing` runs `docker compose rm -sf tempo` in the install directory unless the size is large.

Behaviour the spec fixes and the implementer follows: the check order, the DNS check (HTTPS only; public IP from `curl -fsS4 --max-time 5 https://api.ipify.org`, falling back to the first `hostname -I` address; names resolved with `getent ahostsv4`; the wildcard probed with a random name), `get.docker.com` only as root and after a yes, no prompts with `--yes` or without a readable terminal, waiting up to 300 s for `/healthz` (`curl -k --resolve <host>:443:127.0.0.1 https://<host>/healthz` with HTTPS, `-H "Host: <host>" http://127.0.0.1/healthz` without), up to three `docker compose exec -T controlplane controlplane setup-link </dev/null` tries 2 s apart, and `this Kalzone already has an owner` on its stderr meaning the owner exists. Validation, before any check that touches Docker: the domain (after lowercasing), `--size`, an email matching `^[^@[:space:]]+@[^@[:space:]]+\.[^@[:space:]]+$`, a webhook matching `^https://[^[:space:]$#\"'\'']+$`. Non-interactive without a domain from a flag or the existing `.env` dies with `pass --domain example.com`. The size prompt takes `1`, `2`, `3` or the name, defaulting to the existing `.env`'s `KALZONE_SIZE`, else to `size_for_memory` of `/proc/meminfo`'s `MemTotal`. `.env` is written through a temporary file with mode 600 and a rename. `compose.yml` downloads to a temporary file and is renamed only after `curl -fsSL` succeeds. The script defines `KALZONE_RELEASE=edge` as a line of its own, the default for `--version`.

- [ ] **Step 1: Write the failing tests in `install/test/installer.sh`**

Plain bash with `set -euo pipefail`, sourcing `install/install.sh`, each test a function, `ok <name>` per pass, exit 1 on the first failure. Cases:
- `size_for_memory`: `1900000`→small, `3145727`→small, `3145728`→medium, `3900000`→medium, `7900000`→large.
- `size_settings small` prints exactly the four small lines and no `COMPOSE_PROFILES`; `size_settings large` includes `COMPOSE_PROFILES=tracing`; `size_settings medium` prints the medium values.
- `compose_url_for edge` and `compose_url_for 0.2.0` print the two URLs above.
- `valid_domain` accepts `acme.dev`, `localtest.me`, `a-b.example.co.uk`; refuses `Example.com`, `https://acme.dev`, `acme.dev.`, `localhost`, `acme.dev:8080`, empty.
- `merged_env` over a file holding `KALZONE_VERSION=0.1.0`, `GITHUB_CLIENT_ID=x`, `KALZONE_DOMAIN=old.dev`, `KALZONE_HOST=kalzone.old.dev`, `COMPOSE_PROFILES=tracing`, with answers domain `new.dev`, host `kalzone.new.dev`, size small: keeps the first two lines, writes `KALZONE_DOMAIN=new.dev`, no `KALZONE_HOST` line, no `COMPOSE_PROFILES` line, `KALZONE_SIZE=small`, the small lines; a host `console.new.dev` is written.
- Writing `.env` leaves mode 600 (`stat -c %a`).
- `ask` with `TTY_INPUT` pointing at a file holding `acme.dev` and stdin from `/dev/null` sets the variable to `acme.dev`; an empty line gives the default.
- `check_ports` with a stub `ss` on `PATH` printing a LISTEN line for `:80` and a stub `docker` whose `ps` prints nothing dies with a message containing `80`; with a stub `docker` whose `ps` prints an id it succeeds.
- `remove_tempo_unless_tracing` with a stub `docker` recording its arguments: size small records `compose rm -sf tempo`; size large records nothing.
- `bash install/install.sh --yes --dir "$(mktemp -d)" </dev/null` exits non-zero and prints `pass --domain example.com`; `--size huge` exits non-zero naming `--size`.
- The last non-empty line of `install/install.sh` is the `main` guard, and `bash -n install/install.sh` passes.

- [ ] **Step 2: Run them to see them fail**

Run: `bash install/test/installer.sh` — Expected: FAIL (no `install/install.sh`).

- [ ] **Step 3: Implement `install/install.sh`**

`#!/usr/bin/env bash`, `set -euo pipefail`. Output plain lines with `✓`/`✗` marks as in the spec's sketch; errors to stderr through one `die` function.

- [ ] **Step 4: Publish it with each release**

In `publish.yml`'s release job, pin it like `compose.yml`: `sed "s/^KALZONE_RELEASE=edge$/KALZONE_RELEASE=$version/" install/install.sh > install.sh`, fail unless `grep -qx "KALZONE_RELEASE=$version" install.sh`, and attach it: `gh release create "$GITHUB_REF_NAME" compose.yml install.sh --generate-notes`.

- [ ] **Step 5: Document it**

README quick start and `docs/self-hosting.md`'s Install section lead with `curl -fsSL https://github.com/klzn-labs/kalzone/releases/latest/download/install.sh | sudo bash`, show the `--yes` form with `--domain` and `--size`, and list the flags with what each sets. The current manual steps stay as "Install by hand". The sizes table from the spec goes in. Upgrade: re-run the installer; it downloads the release's `compose.yml` and keeps `.env`.

- [ ] **Step 6: Verify**

Run: `bash install/test/installer.sh && make test-install` — Expected: every `ok`, exit 0. `shellcheck` is not installed locally; CI runs it.

- [ ] **Step 7: Commit**

```bash
git add install/install.sh install/test/installer.sh Makefile .github/workflows README.md docs/self-hosting.md
git commit -m "Install Kalzone with one command that asks, sizes the server and prints the setup link"
```

### Task 3: The end-to-end test installs through install.sh

**Files:**
- Modify: `install/test/e2e.sh`

**Interfaces:**
- Consumes: Task 2's flags and output lines.

- [ ] **Step 1: Change the test**

- Export only `KALZONE_VERSION=ci`; the installer's `.env` carries the rest. Commands that need compose read `$KALZONE_ROOT/compose.yml` (so its `.env` applies); cleanup falls back to the repository's file with `KALZONE_DOMAIN=localtest.me` set inline when the installer never wrote one.
- Check 1 is unchanged.
- Check 2 runs `bash "$INSTALL/install.sh" --yes --domain localtest.me --http --size small --dir "$KALZONE_ROOT" --compose-url "file://$INSTALL/compose.yml" </dev/null`, keeps its output, requires exit 0, the console answering `/healthz`, MySQL's memory limit `536870912` (`docker inspect -f '{{.HostConfig.Memory}}' kalzone-mysql-1`) and no `kalzone-tempo-1` container. Pass line: `2 install.sh --size small started Kalzone: http://kalzone.localtest.me/healthz answers, MySQL capped at 512 MiB, no Tempo`.
- Check 3 takes the link from the installer's `Create your account: ` line instead of running `setup-link`.
- Check 6 runs the installer again with only `--yes --dir "$KALZONE_ROOT" --compose-url "file://$INSTALL/compose.yml"`, requires `.env` byte-identical to before, an output line `Kalzone is running: http://kalzone.localtest.me`, and everything check 6 already requires. Pass line: `6 a second install.sh kept .env and every source secret, ran prepare and init again, and both routes still answer`.

- [ ] **Step 2: Run it**

Run: `make e2e-install` — Expected: `ok 1` … `ok 7`, exit 0. On a loaded machine a Grafana timeout can fail check 4; run again before suspecting the change.

- [ ] **Step 3: Commit**

```bash
git add install/test/e2e.sh
git commit -m "Run the end-to-end install through install.sh"
```
