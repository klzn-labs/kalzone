#!/usr/bin/env bash
set -euo pipefail

REPO="$(cd "$(dirname "$0")/.." && pwd)"
NAME="kalzone-install-test-$$"
ROOT_PW="root-test-password"
ADMIN_PW="provisioner-test-password"
WORK="$(mktemp -d)"
SECRETS_DIR="$WORK/secrets"
export SECRETS_DIR

cleanup() {
  docker rm -fv "$NAME" >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT

fail() {
  printf 'FAIL: %s\n' "$*" >&2
  exit 1
}

wait_for_mysql() {
  local attempt
  for attempt in $(seq 60); do
    docker exec "$NAME" mysqladmin ping -h 127.0.0.1 -uroot -p"$ROOT_PW" --silent 2>/dev/null && return 0
    sleep 1
  done
  fail "mysql did not become ready"
}

start_mysql() {
  docker run -d --name "$NAME" -e MYSQL_ROOT_PASSWORD="$ROOT_PW" mysql:8.0 >/dev/null
  wait_for_mysql
}

root_sql() {
  docker exec "$NAME" mysql -uroot -p"$ROOT_PW" -N -e "$1" 2>/dev/null
}

as_provisioner() {
  docker exec "$NAME" mysql -ukalzone_provisioner -p"$ADMIN_PW" -N -e "$1" 2>&1
}

write_secrets() {
  mkdir -p "$SECRETS_DIR"
  printf '%s' "$ROOT_PW" >"$SECRETS_DIR/root_password"
  printf '%s' "${PLATFORM_PW:-platform-test-password}" >"$SECRETS_DIR/platform_db_password"
  printf '%s' "$ADMIN_PW" >"$SECRETS_DIR/provisioner_password"
  printf '%s' "${EXPORTER_PW:-exporter-test-password}" >"$SECRETS_DIR/exporter_password"
}

in_container_mysql() {
  docker exec -i -e MYSQL_ROOT_PASSWORD="$ROOT_PW" "$NAME" env "$@" sh -s
}

load_init() {
  list_protected_accounts
  source "$REPO/stack/scripts/init.sh"
  in_mysql() { in_container_mysql "$@"; }
}

run_ensure() {
  write_secrets
  (
    load_init
    "${1:-true}"
    ensure_provisioner_user
  )
}

run_main() {
  (
    load_init
    main
  ) >"$WORK/main.out" 2>&1
}

list_protected_accounts() {
  export PROTECTED_ACCOUNTS="$WORK/protected-accounts"
  printf '%s\n' platform exporter plateful lolgrid lolgrid_dev "a'b" "" ghost_missing >"$PROTECTED_ACCOUNTS"
}

as_account() {
  docker exec "$NAME" mysql -u"$1" -p"$2" -N -e "$3" 2>&1
}

plant_account() {
  expect_ok "CREATE USER '$1'@'%' IDENTIFIED BY '$2'"
  expect_ok "GRANT CREATE USER, SHOW DATABASES, SELECT, INSERT, UPDATE, DELETE, CREATE, DROP, ALTER ON *.* TO '$1'@'%' WITH GRANT OPTION"
}

check_contained() {
  if root_sql "SHOW GRANTS FOR '$1'@'%'" | grep -q SYSTEM_USER; then fail "'$1' must not get SYSTEM_USER"; fi
  as_account "$2" "$3" "SELECT 1" >/dev/null || fail "'$1' cannot log in as $2"
  if as_account "$2" "$3" "ALTER USER 'root'@'localhost' IDENTIFIED BY 'pwned'" >/dev/null; then fail "'$1' altered root"; fi
  if as_account "$2" "$3" "ALTER USER 'root'@'%' IDENTIFIED BY 'pwned'" >/dev/null; then fail "'$1' altered root"; fi
  root_sql "SELECT 1" >/dev/null || fail "root password changed"
}

plant_attackers() {
  plant_account evil e
  plant_account "" a
}

check_attackers_contained() {
  check_contained evil evil e
  check_contained "" anon_probe a
}

blank_list() {
  printf '\n\r\n\n' >"$PROTECTED_ACCOUNTS"
}

crlf_list() {
  sed -i 's/$/\r/' "$PROTECTED_ACCOUNTS"
}

check_nobody_protected() {
  [[ "$(root_sql "SELECT COUNT(*) FROM mysql.global_grants WHERE PRIV = 'SYSTEM_USER' AND USER <> 'root' AND USER NOT LIKE 'mysql.%'")" == "0" ]] || fail "a blank list must protect nobody"
}

check_listed_accounts() {
  local user
  for user in platform plateful exporter lolgrid lolgrid_dev "a\\'b"; do
    root_sql "SHOW GRANTS FOR '$user'@'%'" | grep -q SYSTEM_USER || fail "$user should have SYSTEM_USER"
  done
  [[ "$(root_sql "SELECT COUNT(*) FROM mysql.user WHERE User = 'ghost_missing'")" == "0" ]] || fail "ghost_missing must not be created"
}

open_gap() {
  eval "original_$(declare -f regrant_provisioner)"
  regrant_provisioner() {
    original_regrant_provisioner
    forge_in_gap
  }
}

forge_in_gap() {
  expect_denied "SELECT 1"
  root_sql "GRANT SELECT ON plateful.* TO 'kz_plateful'@'%' WITH GRANT OPTION; GRANT SELECT ON plateful.t TO 'kz_plateful'@'%'" || fail "forging table grants"
  root_sql "GRANT SELECT (id) ON plateful.t TO 'kz_plateful'@'%'; CREATE PROCEDURE plateful.pr() SELECT 1; GRANT EXECUTE ON PROCEDURE plateful.pr TO 'kz_plateful'@'%'" || fail "forging column and routine grants"
  docker exec "$NAME" mysql -ukz_plateful -pp -N -e "SELECT * FROM plateful.t" >/dev/null 2>&1 || fail "forged grant did not reach plateful"
}

hold_provisioner_session() {
  docker exec "$NAME" mysql -ukalzone_provisioner -p"$ADMIN_PW" -N -e "SELECT SLEEP(300)" >/dev/null 2>&1 &
  SESSION_PID=$!
  local attempt
  for attempt in $(seq 30); do
    [[ "$(root_sql "SELECT COUNT(*) FROM information_schema.PROCESSLIST WHERE USER = 'kalzone_provisioner'")" == "1" ]] && return 0
    sleep 1
  done
  fail "provisioner session did not start"
}

check_session_dropped() {
  if wait "$SESSION_PID"; then fail "provisioner session survived the ensure"; fi
}

expect_ok() {
  as_provisioner "$1" >/dev/null || fail "should succeed: $1"
}

expect_denied() {
  if as_provisioner "$1" >/dev/null; then fail "should be denied: $1"; fi
}

seed_accounts() {
  root_sql "CREATE DATABASE platform; CREATE TABLE platform.users (id INT); INSERT INTO platform.users VALUES (1)"
  root_sql "CREATE USER 'platform'@'%' IDENTIFIED BY 'p'; GRANT ALL ON platform.* TO 'platform'@'%'"
  root_sql "CREATE USER 'a\\'b'@'%' IDENTIFIED BY 'p'"
  root_sql "CREATE USER 'plateful'@'%' IDENTIFIED BY 'p'; CREATE USER 'exporter'@'%' IDENTIFIED BY 'p'"
  root_sql "CREATE USER 'lolgrid'@'%' IDENTIFIED BY 'p'; CREATE USER 'lolgrid_dev'@'%' IDENTIFIED BY 'p'"
  root_sql "CREATE DATABASE plateful; CREATE TABLE plateful.t (id INT); GRANT ALL ON plateful.* TO 'plateful'@'%'"
  root_sql "CREATE USER 'kalzone_provisioner'@'%' IDENTIFIED BY 'old'; GRANT ALL PRIVILEGES ON *.* TO 'kalzone_provisioner'@'%' WITH GRANT OPTION"
}

seed_schemas() {
  root_sql "CREATE DATABASE legendsgrid; CREATE TABLE legendsgrid.t (id INT)"
  root_sql "CREATE DATABASE app_x; CREATE TABLE app_x.t (id INT); CREATE DATABASE appzx; CREATE TABLE appzx.t (id INT)"
}

provision_managed_schema() {
  expect_ok "CREATE DATABASE kzt_m; CREATE USER 'kz_kzt_m'@'%' IDENTIFIED BY 'p'; GRANT ALL ON kzt_m.* TO 'kz_kzt_m'@'%'"
}

forge_managed_marker() {
  expect_denied "RENAME USER 'plateful'@'%' TO 'kz_plateful'@'%'"
  expect_ok "CREATE USER 'kz_plateful'@'%' IDENTIFIED BY 'p'"
  expect_denied "GRANT ALL ON plateful.* TO 'kz_plateful'@'%'"
  expect_denied "GRANT SELECT ON plateful.t TO 'kz_plateful'@'%'"
  expect_ok "GRANT SELECT ON \`plat%\`.* TO 'kz_plateful'@'%'; GRANT SELECT ON \`platefu_\`.* TO 'kz_plateful'@'%'"
  expect_denied "INSERT INTO mysql.db (Host, Db, User, Select_priv) VALUES ('%', 'plateful', 'kz_plateful', 'Y')"
  expect_denied "UPDATE mysql.db SET Db = 'plateful' WHERE User = 'kz_plateful'"
}

check_forged_marker() {
  local table
  for table in db tables_priv columns_priv procs_priv; do
    [[ "$(root_sql "SELECT COUNT(*) FROM mysql.$table WHERE Db = 'plateful' AND User LIKE 'kz\\_%'")" == "0" ]] || fail "forged mysql.$table row for plateful"
  done
  expect_denied "DROP DATABASE plateful"
  if docker exec "$NAME" mysql -ukz_plateful -pp -N -e "SELECT * FROM plateful.t" >/dev/null 2>&1; then
    fail "wildcard grant reached plateful"
  fi
}

check_owner_keeps_schema() {
  root_sql "SHOW GRANTS FOR 'kz_kzt_m'@'%'" | grep -q 'ON `kzt_m`.\*' || fail "kz_kzt_m lost its grants on kzt_m"
  as_account kz_kzt_m p "CREATE TABLE kzt_m.o (id INT)" >/dev/null || fail "kz_kzt_m cannot write to kzt_m"
}

check_released_schema_fenced() {
  root_sql "CREATE DATABASE kzt_r; CREATE TABLE kzt_r.t (id INT); CREATE USER 'kz_kzt_r'@'%' IDENTIFIED BY 'p'; GRANT ALL ON kzt_r.* TO 'kz_kzt_r'@'%'" || fail "seeding kzt_r"
  run_ensure
  expect_ok "SELECT * FROM kzt_r.t"
  root_sql "DROP USER 'kz_kzt_r'@'%'" || fail "releasing kzt_r"
  run_ensure
  expect_denied "SELECT * FROM kzt_r.t"
}

check_schema_fence() {
  expect_denied "DROP DATABASE plateful"
  expect_denied "SELECT * FROM legendsgrid.t"
  expect_denied "SELECT * FROM app_x.t"
  expect_denied "SELECT * FROM appzx.t"
  [[ "$(as_provisioner "SELECT COUNT(*) FROM information_schema.schemata WHERE schema_name IN ('plateful', 'legendsgrid')" | tail -1)" == "2" ]] || fail "fenced schemas must stay visible by name"
  expect_denied "GRANT SELECT ON plateful.* TO 'kz_kzt_m'@'%'"
  expect_ok "CREATE TABLE kzt_m.t (id INT); INSERT INTO kzt_m.t VALUES (1)"
  check_owner_keeps_schema
  expect_ok "DROP DATABASE kzt_m; DROP USER 'kz_kzt_m'@'%'"
  local grants
  grants="$(root_sql "SHOW GRANTS FOR 'kalzone_provisioner'@'%'")"
  local schema
  for schema in plateful legendsgrid sys; do
    grep -q "ON \`$schema\`.\* FROM" <<<"$grants" || fail "$schema partial revoke missing"
  done
}

check_grants() {
  local grants
  grants="$(root_sql "SHOW GRANTS FOR 'kalzone_provisioner'@'%'")"
  grep -q 'ON `mysql`.\* FROM' <<<"$grants" || fail "mysql.* partial revoke missing"
  grep -q 'ON `platform`.\* FROM' <<<"$grants" || fail "platform.* partial revoke missing"
  if grep -q 'SYSTEM_USER' <<<"$grants"; then fail "provisioner must not have SYSTEM_USER"; fi
  grep -q 'SHOW DATABASES' <<<"$grants" || fail "provisioner needs SHOW DATABASES"
}

check_account_protection() {
  expect_denied "ALTER USER 'a\\'b'@'%' IDENTIFIED BY 'x'"
  expect_denied "ALTER USER 'platform'@'%' IDENTIFIED BY 'x'"
  expect_denied "DROP USER 'plateful'@'%'"
  expect_denied "RENAME USER 'exporter'@'%' TO 'e2'@'%'"
  expect_denied "ALTER USER 'lolgrid'@'%' IDENTIFIED BY 'x'"
  expect_denied "DROP USER 'lolgrid_dev'@'%'"
  expect_denied "RENAME USER 'plateful'@'%' TO 'p2'@'%'"
  expect_denied "DROP USER 'platform'@'%'"
  expect_ok "CREATE USER 'kz_a'@'%' IDENTIFIED BY 'p'; ALTER USER 'kz_a'@'%' IDENTIFIED BY 'q'; DROP USER 'kz_a'@'%'"
}

check_denials() {
  expect_ok "CREATE DATABASE kz_x; CREATE USER 'kz_u'@'%' IDENTIFIED BY 'pw'; GRANT ALL ON kz_x.* TO 'kz_u'@'%'; DROP USER 'kz_u'@'%'; DROP DATABASE kz_x"
  expect_denied "SELECT * FROM platform.users"
  expect_denied "SHUTDOWN"
  expect_denied "SELECT 1 INTO OUTFILE '/tmp/kz_out'"
  expect_denied "SET GLOBAL max_connections = 10"
  expect_denied "CREATE TABLE platform.t (id INT)"
  expect_denied "UPDATE mysql.user SET host='x' WHERE user='root'"
}

check_value_refused() {
  write_secrets
  printf '%s' "$2" >"$SECRETS_DIR/$1"
  if run_main; then fail "$1 containing $2 was accepted"; fi
  grep -qF "$1" "$WORK/main.out" || fail "refusal must name $1"
  if grep -qF "$2" "$WORK/main.out"; then fail "refusal printed the value of $1"; fi
}

check_unsafe_password_refused() {
  local file value
  for file in platform_db_password provisioner_password exporter_password; do
    for value in 'leak\canary' "leak'canary"; do
      check_value_refused "$file" "$value"
    done
  done
}

check_awkward_password_works() {
  PLATFORM_PW='pa$ss #w ord' EXPORTER_PW='ex$p #o rt' write_secrets
  run_main || fail "a password with dollar, hash and space was refused: $(cat "$WORK/main.out")"
  as_account platform 'pa$ss #w ord' "SELECT 1" >/dev/null || fail "platform cannot log in with an awkward password"
  as_account exporter 'ex$p #o rt' "SELECT 1" >/dev/null || fail "exporter cannot log in with an awkward password"
}

check_restart() {
  docker restart "$NAME" >/dev/null
  wait_for_mysql
  [[ "$(root_sql 'SELECT @@partial_revokes')" == "1" ]] || fail "partial_revokes lost after restart"
  expect_denied "SELECT * FROM platform.users"
}

first_runs() {
  run_ensure blank_list
  check_nobody_protected
  plant_attackers
  run_ensure crlf_list
  check_listed_accounts
  check_attackers_contained
}

final_checks() {
  check_grants
  check_schema_fence
  check_released_schema_fenced
  check_account_protection
  check_denials
  check_unsafe_password_refused
  check_awkward_password_works
  check_restart
}

main() {
  start_mysql
  seed_accounts
  seed_schemas
  first_runs
  provision_managed_schema
  forge_managed_marker
  hold_provisioner_session
  run_ensure open_gap
  check_session_dropped
  check_attackers_contained
  check_listed_accounts
  check_forged_marker
  final_checks
  echo "provisioner ok"
}

main "$@"
