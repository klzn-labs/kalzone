#!/usr/bin/env bash
set -euo pipefail
shopt -s inherit_errexit

INSTALL="$(cd "$(dirname "$0")/.." && pwd)"
CONSOLE=kalzone.localtest.me
APP=whoami-dev.localtest.me
HELPER_IMAGE=alpine:3.22
OWNER_PASSWORD="e2e-owner-$(head -c 6 /dev/urandom | od -An -tx1 | tr -d ' \n' | cut -c1-6)"
TOKEN=""

export KALZONE_DOMAIN=localtest.me KALZONE_HTTPS=off KALZONE_VERSION=ci

compose() {
  docker compose -f "$INSTALL/compose.yml" "$@"
}

fail() {
  printf 'FAIL: %s\n' "$*" >&2
  exit 1
}

pass() {
  printf 'ok %s\n' "$*"
}

wait_until() {
  local limit="$1" what="$2" deadline=$((SECONDS + $1))
  shift 2
  until "$@"; do
    ((SECONDS < deadline)) || fail "$what did not happen within ${limit}s"
    sleep 3
  done
}

refuse_existing_stack() {
  local project=label=com.docker.compose.project=kalzone
  if docker network inspect kalzone >/dev/null 2>&1; then
    fail "a kalzone network already exists on this machine and this test would remove it"
  fi
  [[ -z "$(docker ps -aq --filter "$project")" ]] ||
    fail "a kalzone compose project already exists on this machine and this test would remove it"
  [[ -z "$(docker volume ls -q --filter "$project")" ]] ||
    fail "kalzone volumes already exist on this machine and this test would remove them"
}

remove_apps() {
  local ids
  mapfile -t ids < <(docker ps -aq --filter network=kalzone)
  ((${#ids[@]} == 0)) || docker rm -fv "${ids[@]}" >/dev/null
}

remove_root() {
  [[ -d "${KALZONE_ROOT:-}" ]] || return 0
  docker run --rm -v "$KALZONE_ROOT:/doomed" "$HELPER_IMAGE" find /doomed -mindepth 1 -delete
  rmdir "$KALZONE_ROOT"
}

nothing_left() {
  [[ -z "$(docker ps -aq --filter label=com.docker.compose.project=kalzone)" ]] || return 1
  [[ -z "$(docker volume ls -q --filter label=com.docker.compose.project=kalzone)" ]] || return 1
  ! docker network inspect kalzone >/dev/null 2>&1 || return 1
  [[ ! -e "$KALZONE_ROOT" ]]
}

dump_logs() {
  docker ps -a --filter network=kalzone >&2 || true
  compose logs --no-color --timestamps >&2 || true
}

cleanup() {
  local status=$?
  ((status == 0)) || dump_logs
  remove_apps || true
  compose down -v --remove-orphans >/dev/null 2>&1 || true
  remove_root || printf 'FAIL: could not remove %s\n' "$KALZONE_ROOT" >&2
  nothing_left || { printf 'FAIL: 7 containers, volumes, the network or the root were left behind\n' >&2; status=1; }
  ((status != 0)) || pass "7 down -v and the root removed: nothing left behind"
  exit "$status"
}

check_domain_is_required() {
  local out
  if out="$(env -u KALZONE_DOMAIN docker compose -f "$INSTALL/compose.yml" up -d 2>&1)"; then
    fail "1: docker compose up started without KALZONE_DOMAIN"
  fi
  [[ "$out" == *"add KALZONE_DOMAIN=example.com"* ]] || fail "1: docker compose up without KALZONE_DOMAIN said: $out"
  pass "1 docker compose up without KALZONE_DOMAIN stops with: add KALZONE_DOMAIN=example.com"
}

console_answers() {
  curl -fsS -o /dev/null -H "Host: $CONSOLE" http://127.0.0.1/healthz 2>/dev/null
}

check_stack_starts() {
  compose up -d || fail "2: docker compose up -d failed"
  wait_until 180 "the console answering /healthz" console_answers
  pass "2 docker compose up -d serves http://$CONSOLE/healthz"
}

join_as_owner() {
  curl -sS --fail-with-body -H "Host: $CONSOLE" -H "Origin: http://$CONSOLE" \
    --data-urlencode username=owner --data-urlencode "password=$OWNER_PASSWORD" \
    --data-urlencode "confirm=$OWNER_PASSWORD" --data-urlencode bypass=on "http://127.0.0.1$1"
}

setup_link() {
  local link attempt
  for attempt in 1 2 3; do
    link="$(compose exec -T controlplane controlplane setup-link </dev/null)"
    [[ "$link" != "http://$CONSOLE/join/"* ]] || break
    sleep 2
  done
  printf '%s' "$link"
}

check_owner_setup() {
  local link page
  link="$(setup_link)"
  [[ "$link" == "http://$CONSOLE/join/"* ]] || fail "3: setup-link printed: $link"
  page="$(join_as_owner "${link#"http://$CONSOLE"}")"
  TOKEN="$(sed -n 's/.*id="agent-token"[^>]*value="\([^"]*\)".*/\1/p' <<<"$page")"
  [[ -n "$TOKEN" ]] || fail "3: the setup page showed no agent token"
  pass "3 setup-link printed $CONSOLE/join/..., the owner joined and the page showed the agent token"
}

api() {
  local out args=(-sS --fail-with-body -X "$1" -H "Host: $CONSOLE" -H "Authorization: Bearer $TOKEN")
  [[ -z "${4:-}" ]] || args+=(-H "Content-Type: $3" --data "$4")
  if ! out="$(curl "${args[@]}" "http://127.0.0.1/api/v1$2")"; then
    fail "$1 $2 answered: $out"
  fi
  printf '%s' "$out"
}

running() {
  [[ "$(jq -r .status <<<"$1")" =~ ^(pending|in_progress)$ ]]
}

followed() {
  local deployment="$1"
  for _ in 1 2 3; do
    running "$deployment" || break
    deployment="$(api GET "/deployments/$(jq -r .id <<<"$deployment")?wait=120s")"
  done
  printf '%s' "$deployment"
}

grafana_password() {
  docker run --rm -v "$KALZONE_ROOT/stack:/stack:ro" "$HELPER_IMAGE" sed -n 's/^GRAFANA_ADMIN_PASSWORD=//p' /stack/.env
}

deploy_run_link() {
  curl -fsS -K - "http://127.0.0.1:3000/grafana/api/annotations?tags=whoami-dev&tags=deploy" \
    <<<"user = \"admin:$(grafana_password)\"" | jq -r '.[0].text' | sed -n 's/.*href="\([^"]*\)".*/\1/p'
}

check_run_link() {
  local link
  link="$(deploy_run_link)"
  [[ "$link" == "http://$CONSOLE/"* ]] || fail "4: the deploy annotation links its run to '$link', not to http://$CONSOLE/"
}

check_deploy() {
  local release deployment
  api POST /services application/json \
    '{"slug":"whoami","name":"whoami","owner_team":"default","image_repository":"traefik/whoami"}' >/dev/null
  api PATCH /config/whoami/dev application/merge-patch+json \
    "{\"spec\":{\"host\":\"$APP\",\"port\":80,\"health_path\":\"/\"}}" >/dev/null
  release="$(api POST /releases/registrations application/json '{"service":"whoami","tag":"v1.10"}' | jq -er .id)"
  deployment="$(api POST '/deployments?wait=120s' application/json \
    "{\"service\":\"whoami\",\"environment\":\"dev\",\"release\":\"$release\"}")"
  deployment="$(followed "$deployment")"
  [[ "$(jq -r .status <<<"$deployment")" == succeeded ]] ||
    fail "4: the deployment ended as $deployment with $(api GET "/deployments/$(jq -r .id <<<"$deployment")/events")"
  check_run_link
  pass "4 createService, patchConfig, registerRelease traefik/whoami:v1.10 and createDeployment to dev succeeded; its run link is on http://$CONSOLE/"
}

app_answers() {
  curl -fsS -H "Host: $APP" http://127.0.0.1/ 2>/dev/null | grep -q '^Hostname:'
}

check_app_routed() {
  wait_until 30 "http://$APP answering with Hostname:" app_answers
  pass "5 http://$APP answers 200 with Hostname:"
}

source_digests() {
  docker run --rm -v "$KALZONE_ROOT/secrets/platform/source:/source:ro" "$HELPER_IMAGE" \
    sh -c 'cd /source && find . -type f -exec sha256sum {} + | sort'
}

started_at() {
  docker inspect -f '{{.State.StartedAt}}' "kalzone-$1-1"
}

check_second_up() {
  local digests prepared initialised
  digests="$(source_digests)"
  prepared="$(started_at prepare)"
  initialised="$(started_at init)"
  compose up -d || fail "6: the second docker compose up -d failed"
  [[ "$(started_at prepare)" != "$prepared" ]] || fail "6: prepare did not run again"
  [[ "$(started_at init)" != "$initialised" ]] || fail "6: init did not run again"
  [[ -n "$digests" && "$(source_digests)" == "$digests" ]] || fail "6: the source secrets changed on the second up"
  wait_until 60 "the console answering /healthz after the second up" console_answers
  wait_until 60 "http://$APP answering after the second up" app_answers
  pass "6 a second up ran prepare and init again, kept every source secret, and both routes still answer"
}

main() {
  refuse_existing_stack
  KALZONE_ROOT="$(mktemp -d)"
  export KALZONE_ROOT
  trap cleanup EXIT
  check_domain_is_required
  check_stack_starts
  check_owner_setup
  check_deploy
  check_app_routed
  check_second_up
}

main "$@"
