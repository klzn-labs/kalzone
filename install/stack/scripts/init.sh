#!/usr/bin/env bash
set -euo pipefail

SECRETS_DIR="${SECRETS_DIR:-/run/secrets/kalzone}"

secret() {
  cat "$SECRETS_DIR/$1"
}

in_mysql() {
  env "$@" sh -s
}

refuse_unsafe_password() {
  local value
  value="$(secret "$1")"
  [[ "$value" != *[\\\']* ]] && return 0
  printf 'init: %s cannot contain a backslash or a single quote\n' "$1" >&2
  exit 1
}

refuse_unsafe_passwords() {
  local name
  for name in platform_db_password provisioner_password exporter_password; do
    refuse_unsafe_password "$name"
  done
}

protected_account_hexes() {
  local name file="${PROTECTED_ACCOUNTS:-}"
  if [[ -f "$file" ]]; then
    while IFS= read -r name || [[ -n "$name" ]]; do
      name="${name//$'\r'/}"
      [[ -n "$name" ]] || continue
      printf "'%s'," "$(printf '%s' "$name" | od -An -tx1 -v | tr -d ' \n' | tr a-f A-F)"
    done <"$file"
  fi
  printf "'x'"
}

ensure_exporter_user() {
  in_mysql MYSQLD_EXPORTER_PASSWORD="$(secret exporter_password)" <<'SH'
mysql -uroot -p"$MYSQL_ROOT_PASSWORD" <<SQL
CREATE USER IF NOT EXISTS 'exporter'@'%' IDENTIFIED BY '$MYSQLD_EXPORTER_PASSWORD' WITH MAX_USER_CONNECTIONS 3;
ALTER USER 'exporter'@'%' IDENTIFIED BY '$MYSQLD_EXPORTER_PASSWORD';
GRANT PROCESS, REPLICATION CLIENT, SELECT ON *.* TO 'exporter'@'%';
SQL
SH
}

ensure_platform_database() {
  in_mysql PLATFORM_DB_PASSWORD="$(secret platform_db_password)" <<'SH'
mysql -uroot -p"$MYSQL_ROOT_PASSWORD" <<SQL
CREATE DATABASE IF NOT EXISTS platform;
CREATE USER IF NOT EXISTS 'platform'@'%' IDENTIFIED BY '$PLATFORM_DB_PASSWORD' WITH MAX_USER_CONNECTIONS 10;
ALTER USER 'platform'@'%' IDENTIFIED BY '$PLATFORM_DB_PASSWORD';
GRANT ALL PRIVILEGES ON platform.* TO 'platform'@'%';
SQL
SH
}

protect_listed_accounts() {
  local listed
  listed="$(protected_account_hexes)"
  in_mysql LISTED="$listed" <<'SH'
set -e
statements=$(mysql -uroot -p"$MYSQL_ROOT_PASSWORD" -N -r -e "SELECT CONCAT('GRANT SYSTEM_USER ON *.* TO ', QUOTE(User), '@', QUOTE(Host), ';') FROM mysql.user WHERE Host = '%' AND User <> '' AND HEX(User) IN ($LISTED) AND User <> 'kalzone_provisioner' AND User NOT LIKE 'kz\\_%'")
printf '%s\n' "$statements" | mysql -uroot -p"$MYSQL_ROOT_PASSWORD"
SH
}

ensure_provisioner_user() {
  local password fenced
  password="$(secret provisioner_password)"
  [[ -n "$password" ]] || return 1
  protect_listed_accounts
  lock_provisioner "$password"
  disconnect_provisioner
  fenced="$(unmanaged_schemas)"
  regrant_provisioner
  fence_app_schemas "$fenced"
  revoke_fenced_grants "$fenced"
  unlock_provisioner
}

lock_provisioner() {
  in_mysql DATABASES_ADMIN_PASSWORD="$1" <<'SH'
mysql -uroot -p"$MYSQL_ROOT_PASSWORD" <<SQL
SET PERSIST partial_revokes = ON;
CREATE USER IF NOT EXISTS 'kalzone_provisioner'@'%' IDENTIFIED BY '$DATABASES_ADMIN_PASSWORD' WITH MAX_USER_CONNECTIONS 3 ACCOUNT LOCK;
ALTER USER 'kalzone_provisioner'@'%' IDENTIFIED BY '$DATABASES_ADMIN_PASSWORD' ACCOUNT LOCK;
SQL
SH
}

disconnect_provisioner() {
  in_mysql <<'SH'
set -e
for attempt in 1 2 3 4 5 6 7 8 9 10; do
  kills=$(mysql -uroot -p"$MYSQL_ROOT_PASSWORD" -N -r -e "SELECT CONCAT('KILL ', ID, ';') FROM information_schema.PROCESSLIST WHERE USER = 'kalzone_provisioner'")
  [ -z "$kills" ] && exit 0
  printf '%s\n' "$kills" | mysql -uroot -p"$MYSQL_ROOT_PASSWORD" --force 2>/dev/null || true
  sleep 1
done
exit 1
SH
}

unmanaged_schemas() {
  in_mysql <<'SH'
set -e
mysql -uroot -p"$MYSQL_ROOT_PASSWORD" -N -r -e "SET SESSION group_concat_max_len = 16777216; SELECT COALESCE(GROUP_CONCAT(QUOTE(HEX(SCHEMA_NAME))), QUOTE('')) FROM information_schema.SCHEMATA WHERE SCHEMA_NAME NOT IN ('information_schema', 'performance_schema') AND NOT EXISTS (SELECT 1 FROM mysql.db WHERE db.Host = '%' AND db.User = CONCAT('kz_', SCHEMA_NAME) COLLATE utf8mb3_bin AND db.Db = SCHEMA_NAME COLLATE utf8mb3_bin)"
SH
}

regrant_provisioner() {
  in_mysql <<'SH'
mysql -uroot -p"$MYSQL_ROOT_PASSWORD" <<SQL
REVOKE ALL PRIVILEGES, GRANT OPTION FROM 'kalzone_provisioner'@'%';
GRANT SELECT, INSERT, UPDATE, DELETE, CREATE, DROP, REFERENCES, INDEX, ALTER, CREATE TEMPORARY TABLES, LOCK TABLES, EXECUTE, CREATE VIEW, SHOW VIEW, CREATE ROUTINE, ALTER ROUTINE, EVENT, TRIGGER ON *.* TO 'kalzone_provisioner'@'%' WITH GRANT OPTION;
GRANT CREATE USER, SHOW DATABASES ON *.* TO 'kalzone_provisioner'@'%';
REVOKE ALL PRIVILEGES ON mysql.* FROM 'kalzone_provisioner'@'%';
REVOKE ALL PRIVILEGES ON platform.* FROM 'kalzone_provisioner'@'%';
SQL
SH
}

fence_app_schemas() {
  in_mysql FENCED="$1" <<'SH'
set -e
statements=$(mysql -uroot -p"$MYSQL_ROOT_PASSWORD" -N -r -e "SELECT CONCAT('REVOKE ALL PRIVILEGES ON \`', REPLACE(SCHEMA_NAME, '\`', '\`\`'), '\`.* FROM ''kalzone_provisioner''@''%'';') FROM information_schema.SCHEMATA WHERE HEX(SCHEMA_NAME) IN ($FENCED)")
printf '%s\n' "$statements" | mysql -uroot -p"$MYSQL_ROOT_PASSWORD"
SH
}

revoke_fenced_grants() {
  in_mysql FENCED="$1" <<'SH'
set -e
held="User LIKE 'kz\\_%' AND HEX(Db) IN ($FENCED)"
quoted() { printf "CONCAT('\`', REPLACE(%s, '\`', '\`\`'), '\`')" "$1"; }
revokes() {
  for privilege in 'ALL PRIVILEGES' 'GRANT OPTION'; do
    printf "SELECT CONCAT('REVOKE %s ON ', %s, ' FROM ', QUOTE(User), '@', QUOTE(Host), ';') FROM mysql.%s WHERE %s UNION ALL " "$privilege" "$1" "$2" "$held"
  done
}
targets="$(revokes "CONCAT($(quoted Db), '.*')" db)$(revokes "CONCAT($(quoted Db), '.', $(quoted Table_name))" tables_priv)$(revokes "CONCAT(Routine_type, ' ', $(quoted Db), '.', $(quoted Routine_name))" procs_priv)"
statements=$(mysql -uroot -p"$MYSQL_ROOT_PASSWORD" -N -r -e "${targets% UNION ALL }")
printf '%s\n' "$statements" | mysql -uroot -p"$MYSQL_ROOT_PASSWORD" --force 2>/dev/null || true
left=$(mysql -uroot -p"$MYSQL_ROOT_PASSWORD" -N -r -e "SELECT (SELECT COUNT(*) FROM mysql.db WHERE $held) + (SELECT COUNT(*) FROM mysql.tables_priv WHERE $held) + (SELECT COUNT(*) FROM mysql.columns_priv WHERE $held) + (SELECT COUNT(*) FROM mysql.procs_priv WHERE $held)")
[ "$left" = "0" ]
SH
}

unlock_provisioner() {
  in_mysql <<'SH'
mysql -uroot -p"$MYSQL_ROOT_PASSWORD" -e "ALTER USER 'kalzone_provisioner'@'%' ACCOUNT UNLOCK"
SH
}

main() {
  MYSQL_ROOT_PASSWORD="$(secret root_password)"
  export MYSQL_ROOT_PASSWORD
  refuse_unsafe_passwords
  ensure_exporter_user
  ensure_platform_database
  ensure_provisioner_user
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  main "$@"
fi
