#!/usr/bin/env bash
set -euo pipefail

KALZONE_RELEASE=edge
TTY_INPUT="${TTY_INPUT:-/dev/tty}"
INSTALL_DIR=/opt/kalzone
INTERACTIVE=0
MEMORY_KIB=0
GRAFANA_SECONDS=180
RELEASE=""
VALUE_FLAGS=" domain host email size webhook version dir compose-url "
MANAGED_KEYS=(KALZONE_DOMAIN KALZONE_HOST KALZONE_HTTPS KALZONE_ACME_EMAIL KALZONE_ALERT_WEBHOOK KALZONE_ROOT
  KALZONE_SIZE KALZONE_MYSQL_BUFFER_POOL KALZONE_MYSQL_MEMORY KALZONE_METRICS_RETENTION KALZONE_PROMETHEUS_MEMORY
  COMPOSE_PROFILES)
declare -gA ANSWERS=() FLAGS=()

say() {
  printf '  ✓ %s\n' "$*"
}

warn() {
  printf '  ✗ %s\n' "$*"
}

note() {
  printf '  %s\n' "$*"
}

die() {
  printf '  ✗ %s\n' "$*" >&2
  exit 1
}

usage() {
  cat <<EOF
Installs Kalzone with Docker Compose, starts it and prints the link that creates the owner account.

  curl -fsSL https://github.com/klzn-labs/kalzone/releases/latest/download/install.sh | sudo bash
  curl -fsSL …/install.sh | sudo bash -s -- --domain example.com --size medium --yes

Each option answers one question; answers already in .env are the defaults.
  --domain D         domain your apps live under, like example.com
  --host H           console host name (default kalzone.<domain>)
  --email E          contact address for Let's Encrypt
  --size S           small, medium or large (default from the server's memory)
  --webhook URL      Discord webhook that receives alerts
  --http             serve plain HTTP, only for trying Kalzone on your own machine
  --version V        release whose compose.yml to download (default $KALZONE_RELEASE)
  --dir PATH         where compose.yml, .env and Kalzone's files live (default /opt/kalzone)
  --compose-url URL  download compose.yml from URL instead
  --yes              ask nothing and take every default, as without a terminal
  --help             show this help
EOF
}

parse_flags() {
  while (($# > 0)); do
    case "$1" in
      --yes) FLAGS[yes]=1 ;;
      --http) FLAGS[http]=1 ;;
      --help | -h) usage; exit 0 ;;
      *) take_value_flag "$@"; shift ;;
    esac
    shift
  done
}

take_value_flag() {
  [[ "$1" == --* && "$VALUE_FLAGS" == *" ${1#--} "* ]] || die "unknown option $1; see --help"
  (($# > 1)) || die "$1 needs a value"
  FLAGS[${1#--}]="$2"
}

validate_flags() {
  lowercase_flag domain
  lowercase_flag host
  lowercase_flag size
  [[ -z "${FLAGS[version]:-}" ]] || FLAGS[version]="${FLAGS[version]#v}"
  check_flag domain valid_domain
  check_flag host valid_host
  check_flag email valid_email
  check_flag webhook valid_webhook
  check_flag size valid_size
  check_flag version supported_version
  check_flag dir valid_dir
  INSTALL_DIR="$(realpath -m -- "${FLAGS[dir]:-/opt/kalzone}")"
}

lowercase_flag() {
  [[ -z "${FLAGS[$1]:-}" ]] || FLAGS[$1]="${FLAGS[$1],,}"
}

check_flag() {
  [[ -n "${FLAGS[$1]+set}" ]] || return 0
  "$2" "${FLAGS[$1]}" || die "--$1 must be $(rule_for "$2")"
}

rule_for() {
  case "$1" in
    valid_domain | lower_domain) printf 'a domain name like example.com, without https:// or a trailing dot' ;;
    valid_host | lower_host) printf 'a host name like kalzone.example.com' ;;
    valid_email) printf 'an email address like me@example.com without spaces, quotes, \\, $ or #, or empty' ;;
    valid_webhook) printf 'an https:// URL without spaces, quotes, $ or #, or empty' ;;
    valid_size) printf 'small, medium or large' ;;
    size_choice) printf '1, 2, 3, small, medium or large' ;;
    supported_version) printf 'edge or a release from 0.2.0 on, the first one with install.sh' ;;
    valid_dir) printf 'a directory path of letters, digits, ., _, - and /, other than /' ;;
  esac
}

valid_domain() {
  local pattern='^[a-z0-9-]+(\.[a-z0-9-]+)+$'
  [[ "$1" =~ $pattern ]]
}

valid_host() {
  valid_domain "$1"
}

lower_domain() {
  valid_domain "${1,,}"
}

lower_host() {
  valid_domain "${1,,}"
}

valid_email() {
  local part='[^@[:space:]$#"'\''\]+'
  local pattern="^$part@$part\\.$part\$"
  [[ -z "$1" || "$1" =~ $pattern ]]
}

valid_webhook() {
  local pattern='^https://[^[:space:]$#"'\'']+$'
  [[ -z "$1" || "$1" =~ $pattern ]]
}

valid_size() {
  [[ "$1" == small || "$1" == medium || "$1" == large ]]
}

supported_version() {
  local pattern='^([0-9]+)\.([0-9]+)\.[0-9]+$'
  [[ "$1" != edge ]] || return 0
  [[ "$1" =~ $pattern ]] || return 1
  ((10#${BASH_REMATCH[1]} > 0 || 10#${BASH_REMATCH[2]} >= 2))
}

valid_dir() {
  local pattern='^[A-Za-z0-9._/-]+$'
  [[ "$1" =~ $pattern && "$(realpath -m -- "$1")" != / ]]
}

check_platform() {
  local system arch line
  system="$(uname -s)"
  arch="$(uname -m)"
  [[ "$system" == Linux ]] || die "Kalzone runs on Linux, and this is $system"
  [[ "$arch" == x86_64 ]] || die "Kalzone's images are built for x86-64, and this server is $arch"
  MEMORY_KIB="$(memory_kib)"
  line="x86-64 · $(os_name) · $(gb "$MEMORY_KIB") GB memory"
  if ((MEMORY_KIB < 1887437)); then
    warn "$line: Kalzone needs about 2 GB and may run out of memory"
    return 0
  fi
  say "$line"
}

memory_kib() {
  local kib
  kib="$(awk '/^MemTotal:/ { print $2 }' /proc/meminfo 2>/dev/null)" || kib=0
  printf '%s\n' "${kib:-0}"
}

gb() {
  awk -v kib="$1" 'BEGIN { printf "%.1f\n", kib / 1048576 }'
}

os_name() {
  local name
  name="$(os_field NAME) $(os_field VERSION_ID)"
  name="${name% }"
  printf '%s\n' "${name:-Linux}"
}

os_field() {
  [[ -r /etc/os-release ]] || return 0
  awk -F= -v key="$1" '$1 == key { gsub(/"/, "", $2); print $2; exit }' /etc/os-release
}

check_directory() {
  mkdir -p -- "$INSTALL_DIR" 2>/dev/null || die "cannot create $INSTALL_DIR: run the installer with sudo"
  [[ -w "$INSTALL_DIR" ]] || die "cannot write to $INSTALL_DIR: run the installer with sudo"
  [[ ! -e "$INSTALL_DIR/.env" || -r "$INSTALL_DIR/.env" ]] || die "cannot read $INSTALL_DIR/.env: run the installer with sudo"
}

choose_release() {
  local pin
  pin="$(existing KALZONE_VERSION)"
  if [[ -n "${FLAGS[version]:-}" ]]; then
    move_pin "$pin"
    return 0
  fi
  RELEASE="${pin:-$KALZONE_RELEASE}"
  [[ -n "$pin" ]] || return 0
  supported_version "$pin" || die "KALZONE_VERSION=$pin in $INSTALL_DIR/.env pins a release this installer cannot \
install, as it needs edge or 0.2.0 or later: change or delete that line, or pass --version to move it"
  say "Kalzone stays on $pin, pinned by KALZONE_VERSION in $INSTALL_DIR/.env; --version moves it"
}

move_pin() {
  RELEASE="${FLAGS[version]}"
  [[ -n "$1" ]] || return 0
  ANSWERS[KALZONE_VERSION]="$RELEASE"
  [[ "$1" == "$RELEASE" ]] || say "KALZONE_VERSION in $INSTALL_DIR/.env moves from $1 to $RELEASE"
}

choose_mode() {
  INTERACTIVE=0
  if [[ -n "${FLAGS[yes]:-}" ]]; then
    return 0
  fi
  if ! terminal_readable; then
    note "no terminal to ask on, so every question takes its default, as with --yes"
    return 0
  fi
  INTERACTIVE=1
}

terminal_readable() {
  true 2>/dev/null <"$TTY_INPUT"
}

env_value() {
  [[ -r "$1" ]] || return 0
  local value
  value="$(sed -n "s/^$2=//p" "$1" | tail -n 1)"
  unquoted "${value%$'\r'}"
}

unquoted() {
  local pattern='^"(.*)"$|^'\''(.*)'\''$'
  if [[ "$1" =~ $pattern ]]; then
    printf '%s%s\n' "${BASH_REMATCH[1]}" "${BASH_REMATCH[2]}"
    return 0
  fi
  printf '%s\n' "$1"
}

existing() {
  env_value "$INSTALL_DIR/.env" "$1"
}

ask() {
  local reply="" shown="${4-$3}"
  printf '%s%s: ' "$2" "${shown:+ [$shown]}"
  read -r reply <"$TTY_INPUT" || true
  printf -v "$1" '%s' "${reply:-$3}"
}

ask_valid() {
  local tries
  for tries in 1 2 3; do
    ask "$1" "$2" "$3" "${5-$3}"
    "$4" "${!1}" && return 0
    ((tries == 3)) || warn "the answer must be $(rule_for "$4")"
  done
  die "the answer must be $(rule_for "$4")"
}

confirm() {
  local reply=""
  if ((INTERACTIVE == 0)); then
    printf '%s yes\n' "$1"
    return 0
  fi
  printf '%s [Y/n] ' "$1"
  read -r reply <"$TTY_INPUT" || true
  [[ "${reply,,}" != n* ]]
}

pick() {
  local value="${FLAGS[$2]-$4}"
  if ((INTERACTIVE)) && [[ -z "${FLAGS[$2]+set}" ]]; then
    ask_valid value "$3" "$4" "$5" "${6-$4}"
  fi
  settle "$1" "$2" "$value" "$5"
}

settle() {
  "$4" "$3" || die "$1 in $INSTALL_DIR/.env must be $(rule_for "$4"): fix it there or pass --$2"
  ANSWERS[$1]="$3"
}

collect_answers() {
  ANSWERS[KALZONE_HTTPS]="$(https_answer)"
  ANSWERS[KALZONE_ROOT]="$(root_answer)"
  pick_domain
  pick_host
  pick_email
  pick_size
  pick_webhook
}

root_answer() {
  local current
  current="$(existing KALZONE_ROOT)"
  [[ -n "$current" || ! -f "$INSTALL_DIR/.env" ]] || current=/opt/kalzone
  printf '%s\n' "${current:-$INSTALL_DIR}"
}

https_answer() {
  local current
  current="$(existing KALZONE_HTTPS)"
  if [[ -n "${FLAGS[http]:-}" || "${current,,}" == off || "${current,,}" == false ]]; then
    printf 'off\n'
    return 0
  fi
  printf 'on\n'
}

pick_domain() {
  local current
  current="$(existing KALZONE_DOMAIN)"
  current="${current,,}"
  if ((INTERACTIVE == 0)) && [[ -z "${FLAGS[domain]:-$current}" ]]; then
    die "no domain for your apps: pass --domain example.com"
  fi
  pick KALZONE_DOMAIN domain "Domain for your apps" "$current" lower_domain
  ANSWERS[KALZONE_DOMAIN]="${ANSWERS[KALZONE_DOMAIN],,}"
}

pick_host() {
  local domain="${ANSWERS[KALZONE_DOMAIN]}" previous current=""
  previous="$(existing KALZONE_DOMAIN)"
  [[ "${previous,,}" != "$domain" ]] || current="$(existing KALZONE_HOST)"
  current="${current,,}"
  pick KALZONE_HOST host "Console address" "${current:-kalzone.$domain}" lower_host
  ANSWERS[KALZONE_HOST]="${ANSWERS[KALZONE_HOST],,}"
}

pick_email() {
  local current
  current="$(existing KALZONE_ACME_EMAIL)"
  if [[ "${ANSWERS[KALZONE_HTTPS]}" == off ]]; then
    settle KALZONE_ACME_EMAIL email "${FLAGS[email]-$current}" valid_email
    return 0
  fi
  pick KALZONE_ACME_EMAIL email "Email for HTTPS certificates (optional)" "$current" valid_email
}

pick_size() {
  local current
  current="$(existing KALZONE_SIZE)"
  current="${current,,}"
  valid_size "$current" || current="$(size_for_memory "$MEMORY_KIB")"
  if ((INTERACTIVE)) && [[ -z "${FLAGS[size]+set}" ]]; then
    show_size_menu
  fi
  pick KALZONE_SIZE size "Size" "$(size_number "$current")" size_choice
  ANSWERS[KALZONE_SIZE]="$(size_name "${ANSWERS[KALZONE_SIZE]}")"
  size_fits_memory || warn "size ${ANSWERS[KALZONE_SIZE]} is meant for more than the $(gb "$MEMORY_KIB") GB \
this server has, so Kalzone may run out of memory"
}

size_fits_memory() {
  (($(size_number "${ANSWERS[KALZONE_SIZE]}") <= $(size_number "$(size_for_memory "$MEMORY_KIB")")))
}

pick_webhook() {
  local current
  current="$(existing KALZONE_ALERT_WEBHOOK)"
  pick KALZONE_ALERT_WEBHOOK webhook "Alert webhook (Discord, optional)" "$current" valid_webhook \
    "${current:+keep the current one}"
}

show_size_menu() {
  printf 'Server size (%s GB detected)\n' "$(gb "$MEMORY_KIB")"
  printf '  1) small   2 GB   no tracing, 7 days of metrics\n'
  printf '  2) medium  4 GB   no tracing, 15 days of metrics\n'
  printf '  3) large   8 GB+  tracing on, 30 days of metrics\n'
}

size_for_memory() {
  local size=large
  (($1 >= 7340032)) || size=medium
  (($1 >= 3145728)) || size=small
  printf '%s\n' "$size"
}

size_name() {
  case "${1,,}" in
    1 | small) printf 'small\n' ;;
    2 | medium) printf 'medium\n' ;;
    3 | large) printf 'large\n' ;;
    *) return 1 ;;
  esac
}

size_choice() {
  size_name "$1" >/dev/null
}

size_number() {
  case "$1" in
    small) printf '1\n' ;;
    medium) printf '2\n' ;;
    *) printf '3\n' ;;
  esac
}

size_settings() {
  case "$1" in
    small) size_lines 128M 512m 7d 512m ;;
    medium) size_lines 256M 768m 15d 768m ;;
    large) size_lines 1G 2g 30d 1g && printf 'COMPOSE_PROFILES=tracing\n' ;;
    *) return 1 ;;
  esac
}

size_lines() {
  printf 'KALZONE_MYSQL_BUFFER_POOL=%s\nKALZONE_MYSQL_MEMORY=%s\n' "$1" "$2"
  printf 'KALZONE_METRICS_RETENTION=%s\nKALZONE_PROMETHEUS_MEMORY=%s\n' "$3" "$4"
}

show_answers() {
  printf '\n'
  say "apps under *.${ANSWERS[KALZONE_DOMAIN]}, console at $(base_url)"
  say "size ${ANSWERS[KALZONE_SIZE]} ($(gb "$MEMORY_KIB") GB detected)"
}

answer_questions() {
  if ((INTERACTIVE)); then
    printf '\n'
    collect_answers
    return 0
  fi
  show_answers
}

base_url() {
  local scheme=https
  [[ "${ANSWERS[KALZONE_HTTPS]}" != off ]] || scheme=http
  printf '%s://%s\n' "$scheme" "${ANSWERS[KALZONE_HOST]}"
}

check_docker() {
  command -v docker >/dev/null 2>&1 || install_docker
  docker compose version >/dev/null 2>&1 ||
    die "Docker is here without its Compose plugin: add it (https://docs.docker.com/compose/install/linux/) and run the installer again"
  docker info >/dev/null 2>&1 || die "cannot reach the Docker daemon: start it (systemctl start docker) or run the installer with sudo"
  say "Docker $(docker version --format '{{.Server.Version}}' 2>/dev/null) with Compose $(docker compose version --short 2>/dev/null)"
}

install_docker() {
  ((EUID == 0)) || die "Docker not found: install Docker with its Compose plugin, or run the installer with sudo to have it installed"
  confirm "  ✗ Docker not found. Install it now?" || die "Kalzone needs Docker: https://docs.docker.com/engine/install/"
  curl -fsSL https://get.docker.com | sh || die "installing Docker with https://get.docker.com failed"
  systemctl enable --now docker >/dev/null 2>&1 || true
}

check_ports() {
  local port listeners
  if ! command -v ss >/dev/null 2>&1; then
    note "ports 80 and 443 not checked: the ss command is missing"
    return 0
  fi
  if traefik_running; then
    say "ports 80 and 443 belong to Kalzone's Traefik"
    return 0
  fi
  for port in 80 443; do
    listeners="$(ss -Hltn "sport = :$port" 2>/dev/null)" || { note "ports 80 and 443 not checked: ss -Hltn failed"; return 0; }
    [[ -z "$listeners" ]] ||
      die "port $port is taken by another program, often nginx or Apache: stop it, then run the installer again"
  done
  say "ports 80 and 443 are free"
}

traefik_running() {
  [[ -n "$(docker ps -q --filter 'name=^kalzone-traefik-1$' 2>/dev/null)" ]]
}

check_dns() {
  [[ "${ANSWERS[KALZONE_HTTPS]}" == on ]] || return 0
  command -v getent >/dev/null 2>&1 || return 0
  local ip host="${ANSWERS[KALZONE_HOST]}" apps="*.${ANSWERS[KALZONE_DOMAIN]}" width missing=()
  ip="$(public_ip)"
  if [[ -z "$ip" ]]; then
    note "DNS not checked: this server's public IP is unknown"
    return 0
  fi
  width=$((${#host} > ${#apps} ? ${#host} : ${#apps}))
  printf '\n'
  dns_row "DNS  " "$host" "$host" "$ip" "$width" || missing+=("$host")
  dns_row "     " "$apps" "$(dns_probe_name)" "$ip" "$width" || missing+=("$apps")
  ((${#missing[@]} == 0)) || missing_dns "$ip" "$width" "${missing[@]}"
}

public_ip() {
  local ip pattern='^[0-9]+(\.[0-9]+){3}$'
  ip="$(curl -fsS4 --max-time 5 https://api.ipify.org 2>/dev/null)" || ip=""
  [[ "$ip" =~ $pattern ]] || ip="$(hostname -I 2>/dev/null | awk '{ print $1 }')" || ip=""
  printf '%s\n' "$ip"
}

dns_probe_name() {
  printf 'kalzone-dns-check-%s%s.%s\n' "$RANDOM" "$RANDOM" "${ANSWERS[KALZONE_DOMAIN]}"
}

dns_row() {
  local addresses
  addresses="$(getent ahostsv4 "$3" 2>/dev/null | awk '!seen[$1]++ { printf "%s%s", sep, $1; sep = " " }')" || addresses=""
  if [[ " $addresses " == *" $4 "* ]]; then
    printf '%s%-*s → %s ✓\n' "$1" "$5" "$2" "$4"
    return 0
  fi
  printf '%s%-*s → %s ✗\n' "$1" "$5" "$2" "${addresses:-not set}"
  return 1
}

missing_dns() {
  local ip="$1" width="$2" name
  shift 2
  printf '\n  HTTPS certificates and app addresses need these DNS records:\n'
  for name in "$@"; do
    printf '    %-*s  A  %s\n' "$width" "$name" "$ip"
  done
  printf '  Once they resolve, run %sdocker compose restart traefik in %s so Traefik asks for the certificates again.\n' \
    "$(sudo_prefix)" "$INSTALL_DIR"
  confirm "  Continue anyway?" || die "stopped before installing: run the installer again once the records are in place"
}

sudo_prefix() {
  if ((EUID == 0)); then
    printf 'sudo '
  fi
}

install_files() {
  download_compose
  write_env "$INSTALL_DIR"
  printf '\n'
  say "compose.yml and .env written to $INSTALL_DIR"
}

download_compose() {
  local url draft
  url="$(compose_url)"
  draft="$(mktemp "$INSTALL_DIR/.compose.yml.XXXXXX")"
  if ! curl -fsSL --connect-timeout 10 --max-time 120 "$url" -o "$draft"; then
    rm -f "$draft"
    die "could not download compose.yml from $url"
  fi
  chmod 644 "$draft"
  mv -f "$draft" "$INSTALL_DIR/compose.yml"
}

compose_url() {
  printf '%s\n' "${FLAGS[compose-url]:-$(compose_url_for "${RELEASE:-$KALZONE_RELEASE}")}"
}

compose_url_for() {
  if [[ "$1" == edge ]]; then
    printf 'https://raw.githubusercontent.com/klzn-labs/kalzone/main/install/compose.yml\n'
    return 0
  fi
  printf 'https://github.com/klzn-labs/kalzone/releases/download/v%s/compose.yml\n' "$1"
}

write_env() {
  local target="$1/.env" draft
  draft="$(mktemp "$1/.env.XXXXXX")"
  chmod 600 "$draft"
  if ! merged_env "$target" >"$draft"; then
    rm -f "$draft"
    die "could not write $target"
  fi
  mv -f "$draft" "$target"
}

merged_env() {
  unmanaged_lines "$1"
  managed_lines
}

unmanaged_lines() {
  [[ -f "$1" ]] || return 0
  local line
  while IFS= read -r line || [[ -n "$line" ]]; do
    is_managed "${line%%=*}" || kept_line "$line"
  done <"$1"
}

kept_line() {
  if [[ "${1%%=*}" == KALZONE_VERSION && -n "${ANSWERS[KALZONE_VERSION]:-}" ]]; then
    printf 'KALZONE_VERSION=%s\n' "${ANSWERS[KALZONE_VERSION]}"
    return 0
  fi
  printf '%s\n' "$1"
}

is_managed() {
  [[ " ${MANAGED_KEYS[*]} " == *" $1 "* ]]
}

managed_lines() {
  local domain="${ANSWERS[KALZONE_DOMAIN]:-}" host="${ANSWERS[KALZONE_HOST]:-}" size="${ANSWERS[KALZONE_SIZE]:-}"
  env_line KALZONE_DOMAIN "$domain"
  [[ "$host" == "kalzone.$domain" ]] || env_line KALZONE_HOST "$host"
  [[ "${ANSWERS[KALZONE_HTTPS]:-}" != off ]] || env_line KALZONE_HTTPS off
  env_line KALZONE_ACME_EMAIL "${ANSWERS[KALZONE_ACME_EMAIL]:-}"
  env_line KALZONE_ALERT_WEBHOOK "${ANSWERS[KALZONE_ALERT_WEBHOOK]:-}"
  env_line KALZONE_ROOT "${ANSWERS[KALZONE_ROOT]:-}"
  env_line KALZONE_SIZE "$size"
  [[ -z "$size" ]] || size_settings "$size"
}

env_line() {
  [[ -z "$2" ]] || printf '%s=%s\n' "$1" "$2"
}

compose() {
  (
    cd "$INSTALL_DIR" || exit 1
    unset "${MANAGED_KEYS[@]}"
    docker compose "$@"
  )
}

start_kalzone() {
  local log="$INSTALL_DIR/install.log" traefik_was_running=""
  if traefik_running; then
    traefik_was_running=1
  fi
  : >"$log"
  pull_images "$log"
  printf 'Starting Kalzone (first start takes 2–3 minutes)… '
  compose_up "$log" || compose_up "$log" || start_failed "$log" "docker compose up -d failed"
  if [[ -n "$traefik_was_running" ]] && traefik_config_changed; then
    compose_up "$log" --force-recreate traefik || start_failed "$log" "restarting Traefik with its new settings failed"
  fi
  wait_for 300 console_answers || start_failed "$log" "$(base_url)/healthz did not answer within 5 minutes"
  traefik_config_hash >"$INSTALL_DIR/.traefik-config.sha256"
  printf '✓\n'
  wait_for_grafana
}

traefik_config_changed() {
  local stored=""
  stored="$(cat "$INSTALL_DIR/.traefik-config.sha256" 2>/dev/null)" || stored=""
  [[ -z "$stored" || "$stored" != "$(traefik_config_hash)" ]]
}

traefik_config_hash() {
  local file="${ANSWERS[KALZONE_ROOT]}/stack/traefik/traefik.yml"
  [[ -r "$file" ]] || return 0
  sha256sum <"$file" | cut -d ' ' -f 1
}

pull_images() {
  printf 'Downloading images… '
  if compose pull --quiet --ignore-pull-failures >>"$1" 2>&1 </dev/null; then
    printf '✓\n'
    return 0
  fi
  printf '✗ starting with the images this server already has; %s says why\n' "$1"
}

compose_up() {
  local log="$1"
  shift
  compose up -d "$@" >>"$log" 2>&1 </dev/null
}

start_failed() {
  printf '✗\n'
  tail -n 20 "$1" >&2
  die "$2. All of its output is in $1; $(sudo_prefix)docker compose ps and $(sudo_prefix)docker compose logs, \
run in $INSTALL_DIR, show more"
}

wait_for() {
  local deadline=$((SECONDS + $1))
  until "$2"; do
    ((SECONDS < deadline)) || return 1
    sleep 3
  done
}

wait_for_grafana() {
  printf 'Waiting for Grafana to set up its database… '
  if wait_for "$GRAFANA_SECONDS" grafana_answers; then
    printf '✓\n'
    return 0
  fi
  printf '✗ still starting; dashboards and deploy marks appear once it answers\n'
}

grafana_answers() {
  curl -fs -o /dev/null --max-time 5 http://127.0.0.1:3000/grafana/api/health
}

console_answers() {
  local host="${ANSWERS[KALZONE_HOST]}"
  if [[ "${ANSWERS[KALZONE_HTTPS]}" == off ]]; then
    curl -fs -o /dev/null --max-time 5 -H "Host: $host" http://127.0.0.1/healthz
    return
  fi
  curl -kfs -o /dev/null --max-time 5 --resolve "$host:443:127.0.0.1" "https://$host/healthz"
}

remove_tempo_unless_tracing() {
  [[ "${ANSWERS[KALZONE_SIZE]:-}" != large ]] || return 0
  compose rm -sf tempo >/dev/null 2>&1 ||
    warn "could not remove Tempo: run $(sudo_prefix)docker compose rm -sf tempo in $INSTALL_DIR"
}

print_next_step() {
  local errors tries reason
  errors="$(mktemp)"
  for tries in 1 2 3; do
    ((tries == 1)) || sleep 2
    if setup_link_once "$errors"; then
      rm -f "$errors"
      return 0
    fi
  done
  reason="$(tail -n 1 "$errors")"
  rm -f "$errors"
  die "setup-link printed no link (${reason:-no output}). Try it yourself in $INSTALL_DIR: \
$(sudo_prefix)docker compose exec controlplane controlplane setup-link"
}

setup_link_once() {
  local link
  link="$(compose exec -T controlplane controlplane setup-link </dev/null 2>"$1")" || link=""
  if grep -q 'this Kalzone already has an owner' "$1"; then
    printf 'Kalzone is running: %s\n' "$(base_url)"
    return 0
  fi
  [[ "$link" == http*://* ]] || return 1
  printf 'Create your account: %s\n' "$link"
}

main() {
  parse_flags "$@"
  printf 'Kalzone installer\n'
  validate_flags
  check_platform
  check_directory
  choose_release
  choose_mode
  ((INTERACTIVE)) || collect_answers
  check_docker
  check_ports
  answer_questions
  check_dns
  install_files
  start_kalzone
  remove_tempo_unless_tracing
  print_next_step
}

if [[ "${BASH_SOURCE[0]:-$0}" == "$0" ]]; then main "$@"; fi
