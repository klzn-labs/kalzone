#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/../.." || exit 1
source install/install.sh

WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

fail() {
  printf 'FAIL: %s\n' "$*" >&2
  exit 1
}

expect() {
  [[ "$2" == "$3" ]] || fail "$1: expected [$3], got [$2]"
}

contains() {
  [[ "$2" == *"$3"* ]] || fail "$1: expected [$3] in [$2]"
}

lines() {
  printf '%s\n' "$@"
}

stub() {
  mkdir -p "$1"
  printf '#!/usr/bin/env bash\n%s\n' "$3" >"$1/$2"
  chmod +x "$1/$2"
}

fresh_dir() {
  mktemp -d "$WORK/dir.XXXXXX"
}

test_size_for_memory_picks_by_thresholds() {
  expect "1900000 KiB" "$(size_for_memory 1900000)" small
  expect "3145727 KiB" "$(size_for_memory 3145727)" small
  expect "3145728 KiB" "$(size_for_memory 3145728)" medium
  expect "3900000 KiB" "$(size_for_memory 3900000)" medium
  expect "7340031 KiB" "$(size_for_memory 7340031)" medium
  expect "7340032 KiB" "$(size_for_memory 7340032)" large
  expect "7900000 KiB" "$(size_for_memory 7900000)" large
}

test_size_settings_print_each_size() {
  expect small "$(size_settings small)" "$(lines KALZONE_MYSQL_BUFFER_POOL=128M KALZONE_MYSQL_MEMORY=512m \
    KALZONE_METRICS_RETENTION=7d KALZONE_PROMETHEUS_MEMORY=512m)"
  expect medium "$(size_settings medium)" "$(lines KALZONE_MYSQL_BUFFER_POOL=256M KALZONE_MYSQL_MEMORY=768m \
    KALZONE_METRICS_RETENTION=15d KALZONE_PROMETHEUS_MEMORY=768m)"
  expect large "$(size_settings large)" "$(lines KALZONE_MYSQL_BUFFER_POOL=1G KALZONE_MYSQL_MEMORY=2g \
    KALZONE_METRICS_RETENTION=30d KALZONE_PROMETHEUS_MEMORY=1g COMPOSE_PROFILES=tracing)"
}

test_compose_url_for_edge_and_a_release() {
  expect edge "$(compose_url_for edge)" https://raw.githubusercontent.com/klzn-labs/kalzone/main/install/compose.yml
  expect 0.2.0 "$(compose_url_for 0.2.0)" https://github.com/klzn-labs/kalzone/releases/download/v0.2.0/compose.yml
}

test_valid_domain_takes_bare_lowercase_names_only() {
  local name
  for name in acme.dev localtest.me a-b.example.co.uk; do
    valid_domain "$name" || fail "valid_domain refused $name"
  done
  for name in Example.com https://acme.dev acme.dev. localhost acme.dev:8080 ""; do
    ! valid_domain "$name" || fail "valid_domain accepted [$name]"
  done
}

test_valid_email_refuses_what_compose_would_expand_or_cut() {
  local email
  for email in me@acme.dev a.b+c@x.co.uk ""; do
    valid_email "$email" || fail "valid_email refused [$email]"
  done
  for email in "a\$b@x.io" 'a#b@x.io' 'a"b@x.io' "a'b@x.io" 'a\b@x.io' nope a@b 'a b@x.io'; do
    ! valid_email "$email" || fail "valid_email accepted [$email]"
  done
}

test_supported_version_takes_edge_and_releases_from_0_2_0() {
  local version
  for version in edge 0.2.0 0.10.3 1.0.0; do
    supported_version "$version" || fail "supported_version refused $version"
  done
  for version in 0.1.0 0.1.9 latest garbage v0.2.0 0.2 ""; do
    ! supported_version "$version" || fail "supported_version accepted [$version]"
  done
}

test_a_pinned_version_in_env_picks_the_compose_file() {
  INSTALL_DIR="$(fresh_dir)"
  lines KALZONE_DOMAIN=acme.dev KALZONE_VERSION=0.3.0 >"$INSTALL_DIR/.env"
  contains "pin note" "$(choose_release)" "--version moves it"
  choose_release >/dev/null
  expect "pinned" "$(compose_url)" https://github.com/klzn-labs/kalzone/releases/download/v0.3.0/compose.yml
  lines KALZONE_VERSION=edge >"$INSTALL_DIR/.env"
  choose_release >/dev/null
  expect "edge pin" "$(compose_url)" https://raw.githubusercontent.com/klzn-labs/kalzone/main/install/compose.yml
}

test_the_version_flag_beats_the_pin_and_moves_it() {
  INSTALL_DIR="$(fresh_dir)"
  lines KALZONE_VERSION=0.3.0 GITHUB_CLIENT_ID=x >"$INSTALL_DIR/.env"
  FLAGS=([version]=0.4.0)
  choose_release >/dev/null
  expect "flag" "$(compose_url)" https://github.com/klzn-labs/kalzone/releases/download/v0.4.0/compose.yml
  ANSWERS[KALZONE_DOMAIN]=acme.dev
  contains "moved pin" "$(merged_env "$INSTALL_DIR/.env")" $'KALZONE_VERSION=0.4.0\nGITHUB_CLIENT_ID=x\n'
  lines GITHUB_CLIENT_ID=x >"$INSTALL_DIR/.env"
  ANSWERS=([KALZONE_DOMAIN]=acme.dev)
  choose_release >/dev/null
  [[ "$(merged_env "$INSTALL_DIR/.env")" != *KALZONE_VERSION* ]] || fail "--version wrote a pin that was not there"
}

test_unsupported_versions_stop_before_docker() {
  local version out dir
  for version in 0.1.0 latest garbage; do
    dir="$(fresh_dir)"
    lines KALZONE_DOMAIN=acme.dev "KALZONE_VERSION=$version" >"$dir/.env"
    if out="$(run_installer --yes --dir "$dir")"; then fail "pin $version was accepted: $out"; fi
    contains "pin $version" "$out" "KALZONE_VERSION=$version in"
    [[ "$out" != *"must not run"* ]] || fail "pin $version reached docker or curl: $out"
    if out="$(run_installer --yes --domain acme.dev --version "$version" --dir "$(fresh_dir)")"; then
      fail "--version $version was accepted: $out"
    fi
    contains "--version $version" "$out" "--version must be"
  done
}

test_a_stored_email_is_checked_even_with_http() {
  local out
  INSTALL_DIR="$(fresh_dir)"
  INTERACTIVE=0
  lines KALZONE_DOMAIN=acme.dev KALZONE_HTTPS=off "KALZONE_ACME_EMAIL=a\$b@x.io" >"$INSTALL_DIR/.env"
  if out="$(collect_answers 2>&1)"; then
    fail "a stored email with \$ passed: $out"
  fi
  contains "email named" "$out" "KALZONE_ACME_EMAIL in"
}

test_a_size_bigger_than_the_memory_warns() {
  INSTALL_DIR="$(fresh_dir)"
  INTERACTIVE=0
  MEMORY_KIB=3900000
  FLAGS=([size]=large)
  contains "large on 3.7 GB" "$(pick_size)" "may run out of memory"
  FLAGS=([size]=medium)
  [[ "$(pick_size)" != *"run out of memory"* ]] || fail "medium on 3.7 GB warned"
}

test_env_value_prints_the_last_value() {
  local env="$WORK/values.env"
  lines KALZONE_DOMAIN=old.dev KALZONE_DOMAIN=new.dev 'KALZONE_HOST="console.new.dev"' >"$env"
  expect "last value" "$(env_value "$env" KALZONE_DOMAIN)" new.dev
  expect "quoted value" "$(env_value "$env" KALZONE_HOST)" console.new.dev
  expect "absent key" "$(env_value "$env" KALZONE_SIZE)" ""
  expect "missing file" "$(env_value "$WORK/missing.env" KALZONE_DOMAIN)" ""
}

test_merged_env_keeps_unmanaged_lines_and_replaces_managed_ones() {
  local env="$WORK/merge.env"
  lines KALZONE_VERSION=0.1.0 GITHUB_CLIENT_ID=x KALZONE_DOMAIN=old.dev KALZONE_HOST=kalzone.old.dev \
    COMPOSE_PROFILES=tracing >"$env"
  ANSWERS=([KALZONE_DOMAIN]=new.dev [KALZONE_HOST]=kalzone.new.dev [KALZONE_SIZE]=small)
  expect "merged .env" "$(merged_env "$env")" \
    "$(lines KALZONE_VERSION=0.1.0 GITHUB_CLIENT_ID=x KALZONE_DOMAIN=new.dev KALZONE_SIZE=small; size_settings small)"
  ANSWERS[KALZONE_HOST]=console.new.dev
  contains "custom host" "$(merged_env "$env")" $'\nKALZONE_HOST=console.new.dev\n'
}

test_merged_env_writes_every_answer_in_a_fixed_order() {
  local hook=https://discord.com/api/webhooks/1/token
  ANSWERS=([KALZONE_SIZE]=large [KALZONE_ROOT]=/srv/kalzone [KALZONE_ALERT_WEBHOOK]="$hook"
    [KALZONE_ACME_EMAIL]=me@acme.dev [KALZONE_HTTPS]=off [KALZONE_HOST]=kalzone.acme.dev [KALZONE_DOMAIN]=acme.dev)
  expect "every answer" "$(merged_env "$WORK/none.env")" "$(lines KALZONE_DOMAIN=acme.dev KALZONE_HTTPS=off \
    KALZONE_ACME_EMAIL=me@acme.dev "KALZONE_ALERT_WEBHOOK=$hook" KALZONE_ROOT=/srv/kalzone KALZONE_SIZE=large
    size_settings large)"
}

test_write_env_leaves_mode_600_and_no_draft() {
  local dir
  dir="$(fresh_dir)"
  printf 'GITHUB_CLIENT_ID=x\n' >"$dir/.env"
  chmod 644 "$dir/.env"
  ANSWERS=([KALZONE_DOMAIN]=acme.dev [KALZONE_SIZE]=medium)
  write_env "$dir"
  expect "mode" "$(stat -c %a "$dir/.env")" 600
  expect "files" "$(ls -A "$dir")" .env
  contains "kept line" "$(cat "$dir/.env")" GITHUB_CLIENT_ID=x
}

test_ask_reads_the_terminal_not_stdin() {
  local answer=""
  printf 'acme.dev\n' >"$WORK/tty"
  TTY_INPUT="$WORK/tty" ask answer "Domain for your apps" "" </dev/null >/dev/null
  expect "typed answer" "$answer" acme.dev
  printf '\n' >"$WORK/tty"
  TTY_INPUT="$WORK/tty" ask answer "Console address" kalzone.acme.dev <<<"stdin.dev" >/dev/null
  expect "empty line" "$answer" kalzone.acme.dev
}

test_size_question_takes_a_number_or_a_name() {
  INSTALL_DIR="$(fresh_dir)"
  INTERACTIVE=1
  MEMORY_KIB=3900000
  printf '3\n' >"$WORK/tty"
  TTY_INPUT="$WORK/tty" pick_size >/dev/null
  expect "number" "${ANSWERS[KALZONE_SIZE]}" large
  printf 'Small\n' >"$WORK/tty"
  TTY_INPUT="$WORK/tty" pick_size >/dev/null
  expect "name" "${ANSWERS[KALZONE_SIZE]}" small
  printf '\n' >"$WORK/tty"
  TTY_INPUT="$WORK/tty" pick_size >/dev/null
  expect "detected" "${ANSWERS[KALZONE_SIZE]}" medium
}

test_webhook_question_never_shows_the_current_url() {
  local out hook=https://discord.com/api/webhooks/1/secret-token
  INSTALL_DIR="$(fresh_dir)"
  INTERACTIVE=1
  lines "KALZONE_ALERT_WEBHOOK=$hook" >"$INSTALL_DIR/.env"
  printf '\n' >"$WORK/tty"
  out="$(TTY_INPUT="$WORK/tty" pick_webhook; printf '|%s' "${ANSWERS[KALZONE_ALERT_WEBHOOK]}")"
  [[ "${out%|*}" != *secret-token* ]] || fail "the webhook prompt showed the current URL: ${out%|*}"
  expect "kept webhook" "${out##*|}" "$hook"
}

test_a_new_domain_drops_the_old_console_host() {
  INSTALL_DIR="$(fresh_dir)"
  INTERACTIVE=0
  MEMORY_KIB=1900000
  lines KALZONE_DOMAIN=old.dev KALZONE_HOST=console.old.dev KALZONE_SIZE=large >"$INSTALL_DIR/.env"
  collect_answers >/dev/null
  expect "kept host" "${ANSWERS[KALZONE_HOST]}" console.old.dev
  expect "kept size" "${ANSWERS[KALZONE_SIZE]}" large
  FLAGS=([domain]=new.dev)
  collect_answers >/dev/null
  expect "new host" "${ANSWERS[KALZONE_HOST]}" kalzone.new.dev
}

test_the_root_comes_from_dir_unless_env_already_ran_kalzone() {
  INSTALL_DIR="$(fresh_dir)"
  INTERACTIVE=0
  FLAGS=([domain]=acme.dev)
  collect_answers
  expect "fresh install" "${ANSWERS[KALZONE_ROOT]}" "$INSTALL_DIR"
  lines KALZONE_DOMAIN=acme.dev >"$INSTALL_DIR/.env"
  collect_answers
  expect "hand-written .env" "${ANSWERS[KALZONE_ROOT]}" /opt/kalzone
  lines KALZONE_DOMAIN=acme.dev KALZONE_ROOT=/srv/kalzone >"$INSTALL_DIR/.env"
  collect_answers
  expect "installer .env" "${ANSWERS[KALZONE_ROOT]}" /srv/kalzone
}

test_a_second_run_with_yes_keeps_env_byte_identical() {
  INSTALL_DIR="$(fresh_dir)"
  INTERACTIVE=0
  MEMORY_KIB=3900000
  FLAGS=([domain]=localtest.me [http]=1 [size]=small)
  collect_answers
  write_env "$INSTALL_DIR"
  cp "$INSTALL_DIR/.env" "$WORK/first.env"
  FLAGS=()
  ANSWERS=()
  collect_answers
  write_env "$INSTALL_DIR"
  cmp -s "$WORK/first.env" "$INSTALL_DIR/.env" || fail "the second run changed .env: $(diff "$WORK/first.env" "$INSTALL_DIR/.env")"
  expect "first .env" "$(cat "$WORK/first.env")" "$(lines KALZONE_DOMAIN=localtest.me KALZONE_HTTPS=off \
    "KALZONE_ROOT=$INSTALL_DIR" KALZONE_SIZE=small; size_settings small)"
}

test_check_ports_stops_on_a_port_taken_by_another_program() {
  local bin="$WORK/ports-taken" out
  stub "$bin" ss '[[ "$*" != *":80" ]] || echo "LISTEN 0 511 0.0.0.0:80 0.0.0.0:*"'
  stub "$bin" docker 'true'
  if out="$(PATH="$bin:$PATH" check_ports 2>&1)"; then
    fail "check_ports passed with port 80 taken"
  fi
  contains "port named" "$out" "port 80"
}

test_check_ports_accepts_ports_held_by_kalzone_traefik() {
  local bin="$WORK/ports-traefik" out
  stub "$bin" ss 'echo "LISTEN 0 511 0.0.0.0:80 0.0.0.0:*"'
  stub "$bin" docker "echo \"\$*\" >>'$WORK/ports.args'; echo 3f2a9c1d0b7e"
  out="$(PATH="$bin:$PATH" check_ports 2>&1)" || fail "check_ports refused ports held by Kalzone's Traefik: $out"
  contains "docker ps filter" "$(cat "$WORK/ports.args")" "kalzone-traefik-1"
}

test_check_ports_skips_when_ss_fails() {
  local bin="$WORK/ports-old-ss" out
  stub "$bin" ss 'echo "ss: invalid option -- H" >&2; exit 255'
  stub "$bin" docker 'true'
  out="$(PATH="$bin:$PATH" check_ports 2>&1)" || fail "check_ports stopped when ss failed: $out"
  contains "skip note" "$out" "not checked"
}

test_check_ports_skips_without_ss() {
  local out
  mkdir -p "$WORK/empty"
  out="$(PATH="$WORK/empty" check_ports 2>&1)" || fail "check_ports failed without ss: $out"
  contains "skip note" "$out" "not checked"
}

test_remove_tempo_unless_tracing() {
  local bin="$WORK/tempo" log="$WORK/tempo.args"
  stub "$bin" docker "echo \"\$(pwd) \$*\" >>'$log'"
  INSTALL_DIR="$(fresh_dir)"
  ANSWERS=([KALZONE_SIZE]=small)
  PATH="$bin:$PATH" remove_tempo_unless_tracing
  expect "size small" "$(cat "$log")" "$INSTALL_DIR compose rm -sf tempo"
  rm -f "$log"
  ANSWERS=([KALZONE_SIZE]=large)
  PATH="$bin:$PATH" remove_tempo_unless_tracing
  [[ ! -e "$log" ]] || fail "size large ran: $(cat "$log")"
}

forbidden_bin() {
  stub "$WORK/forbidden" docker 'echo "docker must not run" >&2; exit 97'
  stub "$WORK/forbidden" curl 'echo "curl must not run" >&2; exit 97'
  printf '%s' "$WORK/forbidden"
}

start_with_traefik() {
  local bin="$WORK/start-bin"
  stub "$bin" docker "echo \"\$*\" >>'$WORK/start.args'; [[ \"\$1\" != ps || '$1' != running ]] || echo 3f2a9c1d0b7e"
  stub "$bin" curl 'exit 0'
  : >"$WORK/start.args"
  printf 'https: %s\n' "$2" >"${ANSWERS[KALZONE_ROOT]}/stack/traefik/traefik.yml"
  PATH="$bin:$PATH" start_kalzone >/dev/null
  cat "$WORK/start.args"
}

traefik_answers() {
  INSTALL_DIR="$(fresh_dir)"
  ANSWERS=([KALZONE_ROOT]="$INSTALL_DIR" [KALZONE_HOST]=kalzone.acme.dev [KALZONE_HTTPS]=on)
  mkdir -p "$INSTALL_DIR/stack/traefik"
}

test_a_running_traefik_restarts_only_when_its_rendered_config_changed() {
  local recreate="compose up -d --force-recreate traefik"
  traefik_answers
  contains "no stored hash" "$(start_with_traefik running on)" "$recreate"
  [[ "$(start_with_traefik running on)" != *force-recreate* ]] || fail "the same config restarted Traefik"
  contains "config changed" "$(start_with_traefik running off)" "$recreate"
  [[ "$(start_with_traefik running off)" != *force-recreate* ]] || fail "the stored hash was not updated"
}

test_images_are_pulled_before_the_stack_starts() {
  traefik_answers
  contains "pull, then up" "$(start_with_traefik stopped on)" \
    $'compose pull --quiet --ignore-pull-failures\ncompose up -d'
}

test_a_traefik_this_run_started_is_not_restarted() {
  traefik_answers
  [[ "$(start_with_traefik stopped on)" != *force-recreate* ]] || fail "a fresh Traefik was restarted"
  [[ -s "$INSTALL_DIR/.traefik-config.sha256" ]] || fail "no hash stored after a successful start"
  contains "stopped, then changed" "$(start_with_traefik running off)" "compose up -d --force-recreate traefik"
}

start_with_curl() {
  local bin="$WORK/grafana-bin"
  stub "$bin" docker 'exit 0'
  stub "$bin" curl "echo \"\${@: -1}\" >>'$WORK/curl.urls'; $1"
  : >"$WORK/curl.urls"
  PATH="$bin:$PATH" start_kalzone 2>&1
}

test_the_start_waits_for_grafana_after_the_console() {
  traefik_answers
  ANSWERS[KALZONE_HTTPS]=off
  start_with_curl 'exit 0' >/dev/null
  expect "probes in order" "$(cat "$WORK/curl.urls")" "http://127.0.0.1/healthz
http://127.0.0.1:3000/grafana/api/health"
}

test_a_grafana_still_starting_does_not_fail_the_install() {
  local out
  traefik_answers
  ANSWERS[KALZONE_HTTPS]=off
  out="$(GRAFANA_SECONDS=0 start_with_curl "[[ \"\${@: -1}\" != *grafana* ]]")" || fail "start failed: $out"
  contains "warning" "$out" "still starting"
}

run_installer() {
  local bin
  bin="$(forbidden_bin)"
  PATH="$bin:$PATH" bash install/install.sh "$@" </dev/null 2>&1
}

test_yes_without_a_domain_stops_before_docker() {
  local out
  if out="$(run_installer --yes --dir "$(fresh_dir)")"; then
    fail "install.sh --yes without a domain succeeded: $out"
  fi
  contains "domain hint" "$out" "pass --domain example.com"
  [[ "$out" != *"must not run"* ]] || fail "install.sh reached docker or curl: $out"
}

test_an_unknown_size_stops_naming_the_flag() {
  local out
  if out="$(run_installer --yes --domain acme.dev --size huge --dir "$(fresh_dir)")"; then
    fail "install.sh --size huge succeeded: $out"
  fi
  contains "flag named" "$out" "--size must be"
  [[ "$out" != *"must not run"* ]] || fail "install.sh reached docker or curl: $out"
}

test_piped_into_bash_it_runs_main() {
  contains "usage" "$(bash -s -- --help <install/install.sh)" "--domain"
}

test_the_main_guard_is_the_last_line() {
  local last
  last="$(grep -v '^[[:space:]]*$' install/install.sh | tail -n 1)"
  expect "last line" "$last" "if [[ \"\${BASH_SOURCE[0]:-\$0}\" == \"\$0\" ]]; then main \"\$@\"; fi"
  bash -n install/install.sh || fail "bash -n install/install.sh"
}

test_a_download_cut_short_runs_nothing() {
  local total cut out bin
  bin="$(forbidden_bin)"
  total="$(wc -l <install/install.sh)"
  for ((cut = 1; cut < total; cut++)); do
    out="$(head -n "$cut" install/install.sh | PATH="$bin:$PATH" bash 2>/dev/null)" || true
    [[ -z "$out" ]] || fail "the first $cut lines printed: $out"
  done
}

mapfile -t tests < <(compgen -A function test_)
for test in "${tests[@]}"; do
  ("$test")
  printf 'ok %s\n' "${test#test_}"
done
