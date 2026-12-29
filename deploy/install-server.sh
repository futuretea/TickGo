#!/usr/bin/env bash
# Self-contained, idempotent Linux deployment script for TickGo Sync Server.
# Supports both ultra-light bare-metal systemd (~15-25 MB RAM) and Docker Compose (+ optional Caddy auto-HTTPS).
#
# Examples:
#   # Bare-metal systemd (recommended for minimal RAM):
#   curl -fsSL https://raw.githubusercontent.com/futuretea/TickGo/main/deploy/install-server.sh | \
#     sudo bash -s -- --mode binary --email you@example.com
#
#   # Docker Compose with automatic Let's Encrypt HTTPS/WSS:
#   curl -fsSL https://raw.githubusercontent.com/futuretea/TickGo/main/deploy/install-server.sh | \
#     bash -s -- --mode docker --domain sync.example.com --email you@example.com
#
#   # Preview actions without modifying the host:
#   bash deploy/install-server.sh --dry-run --mode binary --email you@example.com

set -euo pipefail
umask 027

DEFAULT_REPO="futuretea/TickGo"
if [[ "$(id -u)" -eq 0 ]]; then
  DEFAULT_INSTALL_DIR="/opt/tickgo"
else
  DEFAULT_INSTALL_DIR="${HOME:-/tmp}/tickgo"
fi
DEFAULT_PORT="8080"
BIN_DEST="/usr/local/bin/tickgo-server"
ENV_DIR="/etc/tickgo"
ENV_FILE="/etc/tickgo/server.env"
DATA_DIR="/var/lib/tickgo"
SYSTEMD_DIR="/etc/systemd/system"

MODE="auto"
VERSION="latest"
VERSION_EXPLICIT="false"
REPO="$DEFAULT_REPO"
INSTALL_DIR="$DEFAULT_INSTALL_DIR"
PORT="$DEFAULT_PORT"
DOMAIN=""
EMAIL=""
PASSWORD=""
LOCAL_BINARY=""
ALLOW_REGISTRATION="false"
TRUST_PROXY="true"
ENABLE_BACKUP_TIMER="true"
DRY_RUN="false"
UNINSTALL="false"
GENERATED_PASSWORD="false"

TMP_WORK=""
cleanup() {
  if [[ -n "$TMP_WORK" && -d "$TMP_WORK" ]]; then
    rm -rf "$TMP_WORK"
  fi
}
trap cleanup EXIT

log() { printf '[tickgo-install] %s\n' "$*"; }
warn() { printf '[tickgo-install] WARNING: %s\n' "$*" >&2; }
die() { printf '[tickgo-install] ERROR: %s\n' "$*" >&2; exit 1; }

usage() {
  cat <<'EOF'
TickGo Sync Server one-click installer (idempotent install / upgrade / uninstall)

Usage:
  install-server.sh [options]

Options:
  --mode <auto|binary|docker>   Deployment mode (default: auto)
                                  binary: static Go binary + hardened systemd unit (~15-25 MB RAM)
                                  docker: prebuilt GHCR image + Compose (+ Caddy TLS if --domain set)
  --version <tag|latest>        Release tag to install, e.g. server-v0.1.0 (default: latest)
  --email <addr>                Optional initial account email (created idempotently, never stored in .env)
  --password <pw>               Optional initial password (min 8 chars; auto-generated if --email set without --password)
  --domain <host>               Optional HTTPS domain (enables Caddy --profile tls in docker mode)
  --port <1-65535>              Local bind port on 127.0.0.1 (default: 8080)
  --dir <path>                  Target directory for docker mode (default: /opt/tickgo as root, ~/tickgo otherwise)
  --binary <path>               Install from a local tickgo-server binary (skips remote download)
  --allow-registration          Keep /api/v1/auth/register enabled (default: false)
  --no-trust-proxy              Disable TICKGO_TRUST_PROXY (default: enabled for reverse proxies)
  --no-backup-timer             Skip installing daily systemd backup timer (binary mode only)
  --repo <owner/name>           GitHub repository (default: futuretea/TickGo)
  --dry-run                     Print planned actions without modifying the system
  --uninstall                   Stop services and remove binaries/units (preserves database & volumes)
  -h, --help                    Show this help message
EOF
}

parse_args() {
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --mode)               [[ $# -ge 2 ]] || die "--mode requires a value"; MODE="$2"; shift 2 ;;
      --version)            [[ $# -ge 2 ]] || die "--version requires a value"; VERSION="$2"; VERSION_EXPLICIT="true"; shift 2 ;;
      --repo)               [[ $# -ge 2 ]] || die "--repo requires a value"; REPO="$2"; shift 2 ;;
      --dir)                [[ $# -ge 2 ]] || die "--dir requires a value"; INSTALL_DIR="$2"; shift 2 ;;
      --port)               [[ $# -ge 2 ]] || die "--port requires a value"; PORT="$2"; shift 2 ;;
      --domain)             [[ $# -ge 2 ]] || die "--domain requires a value"; DOMAIN="$2"; shift 2 ;;
      --email)              [[ $# -ge 2 ]] || die "--email requires a value"; EMAIL="$2"; shift 2 ;;
      --password)           [[ $# -ge 2 ]] || die "--password requires a value"; PASSWORD="$2"; shift 2 ;;
      --binary)             [[ $# -ge 2 ]] || die "--binary requires a value"; LOCAL_BINARY="$2"; shift 2 ;;
      --allow-registration) ALLOW_REGISTRATION="true"; shift ;;
      --no-trust-proxy)     TRUST_PROXY="false"; shift ;;
      --no-backup-timer)    ENABLE_BACKUP_TIMER="false"; shift ;;
      --dry-run)            DRY_RUN="true"; shift ;;
      --uninstall)          UNINSTALL="true"; shift ;;
      -h|--help)            usage; exit 0 ;;
      *)                    die "unknown option: $1 (run with --help for usage)" ;;
    esac
  done
}

validate_inputs() {
  case "$MODE" in
    auto|binary|docker) ;;
    *) die "invalid --mode '$MODE' (expected auto, binary, or docker)" ;;
  esac

  [[ "$REPO" =~ ^[A-Za-z0-9][A-Za-z0-9._-]*/[A-Za-z0-9][A-Za-z0-9._-]*$ && "$REPO" != *..* ]] || die "invalid --repo '$REPO'"
  [[ "$VERSION" == "latest" || ( "$VERSION" =~ ^[A-Za-z0-9][A-Za-z0-9._-]*$ && "$VERSION" != *..* ) ]] || die "invalid --version '$VERSION'"
  if ! [[ "$PORT" =~ ^[1-9][0-9]*$ ]] || (( 10#$PORT < 1 || 10#$PORT > 65535 )); then
    die "invalid --port '$PORT' (expected 1-65535)"
  fi

  if [[ -n "$DOMAIN" ]]; then
    DOMAIN="${DOMAIN#https://}"
    DOMAIN="${DOMAIN#http://}"
    DOMAIN="${DOMAIN%/}"
    [[ "$DOMAIN" =~ ^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$ ]] || die "invalid --domain '$DOMAIN'"
  fi

  if [[ -n "$INSTALL_DIR" ]]; then
    [[ "$INSTALL_DIR" != *"/"$'\n'* && "$INSTALL_DIR" != *$'\n'* && "$INSTALL_DIR" != *$'\r'* ]] || die "invalid --dir"
    if [[ "$UNINSTALL" == "true" && ( "$INSTALL_DIR" == "/" || "$INSTALL_DIR" == "/opt" || "$INSTALL_DIR" == "/etc" ) ]]; then
      die "refusing unsafe --dir '$INSTALL_DIR' during --uninstall"
    fi
  else
    die "--dir cannot be empty"
  fi

  if [[ -n "$EMAIL" ]]; then
    [[ "$EMAIL" != *$'\n'* && "$EMAIL" != *$'\r'* && "$EMAIL" == *@*.* ]] || die "invalid --email '$EMAIL'"
  fi

  if [[ -n "$PASSWORD" ]]; then
    [[ -n "$EMAIL" ]] || die "--password requires --email"
    [[ "$PASSWORD" != *$'\n'* && "$PASSWORD" != *$'\r'* ]] || die "--password cannot contain newlines"
    (( ${#PASSWORD} >= 8 )) || die "--password must be at least 8 characters"
  fi

  if [[ -n "$LOCAL_BINARY" ]]; then
    [[ -f "$LOCAL_BINARY" ]] || die "--binary file not found: $LOCAL_BINARY"
  fi
}

has_docker_compose() {
  command -v docker >/dev/null 2>&1 && docker compose version >/dev/null 2>&1
}

has_systemd() {
  [[ "$(uname -s)" == "Linux" && -d /run/systemd/system ]] && command -v systemctl >/dev/null 2>&1
}

detect_linux_arch() {
  local raw
  raw="$(uname -m)"
  case "$raw" in
    x86_64|amd64)   printf 'amd64' ;;
    aarch64|arm64)  printf 'arm64' ;;
    *)              die "unsupported CPU architecture '$raw' (supported: amd64, arm64)" ;;
  esac
}

resolve_mode() {
  if [[ "$MODE" != "auto" ]]; then
    return
  fi
  if [[ -n "$LOCAL_BINARY" ]]; then
    MODE="binary"
    return
  fi
  if [[ -n "$DOMAIN" ]] && has_docker_compose; then
    MODE="docker"
    return
  fi
  if has_systemd; then
    MODE="binary"
    return
  fi
  if has_docker_compose; then
    MODE="docker"
    return
  fi
  die "could not auto-detect deployment mode: neither systemd nor 'docker compose' is available (pass --mode binary or --mode docker)"
}

generate_password() {
  if command -v openssl >/dev/null 2>&1; then
    openssl rand -base64 24 | tr '+/' '-_' | tr -d '=\n' | cut -c1-24
    return
  fi
  od -An -tx1 -N 16 /dev/urandom | tr -d ' \n'
}

prepare_password_if_needed() {
  if [[ -n "$EMAIL" && -z "$PASSWORD" && "$UNINSTALL" != "true" ]]; then
    PASSWORD="$(generate_password)"
    GENERATED_PASSWORD="true"
  fi
}

compute_sha256() {
  local file="$1"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$file" | awk '{print $1}'
    return
  fi
  if command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$file" | awk '{print $1}'
    return
  fi
  die "neither sha256sum nor shasum is installed for checksum verification"
}

verify_checksum() {
  local file="$1" sums_file="$2" asset_name="$3"
  local expected actual
  expected="$(awk -v name="$asset_name" '$2 == name || $2 == ("*" name) { print $1; exit }' "$sums_file")"
  [[ -n "$expected" ]] || die "checksum entry for '$asset_name' not found in SHA256SUMS.txt"
  actual="$(compute_sha256 "$file")"
  if [[ "$actual" != "$expected" ]]; then
    die "SHA256 mismatch for $asset_name (expected $expected, got $actual)"
  fi
  log "Verified SHA256 checksum for $asset_name ($actual)"
}

release_asset_url() {
  local asset="$1"
  if [[ "$VERSION" == "latest" ]]; then
    printf 'https://github.com/%s/releases/latest/download/%s' "$REPO" "$asset"
  else
    printf 'https://github.com/%s/releases/download/%s/%s' "$REPO" "$VERSION" "$asset"
  fi
}

ghcr_image_ref() {
  local owner_lc tag
  owner_lc="$(printf '%s' "${REPO%%/*}" | tr '[:upper:]' '[:lower:]')"
  if [[ "$VERSION" == "latest" ]]; then
    tag="latest"
  else
    tag="${VERSION#server-}"
    tag="${tag#v}"
  fi
  printf 'ghcr.io/%s/tickgo-server:%s' "$owner_lc" "$tag"
}

require_root_for_binary() {
  if [[ "$DRY_RUN" == "true" ]]; then
    return
  fi
  if [[ "$(id -u)" -ne 0 ]]; then
    die "binary/systemd mode requires root privileges (re-run with sudo)"
  fi
}

write_systemd_units() {
  cat >"${SYSTEMD_DIR}/tickgo-server.service" <<'EOF'
[Unit]
Description=TickGo Self-Hosted Sync Server
Documentation=https://github.com/futuretea/TickGo
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=tickgo
Group=tickgo
StateDirectory=tickgo
StateDirectoryMode=0700
WorkingDirectory=/var/lib/tickgo

Environment=TICKGO_ADDR=127.0.0.1:8080
Environment=TICKGO_DB_PATH=/var/lib/tickgo/tickgo-server.db
Environment=TICKGO_ALLOW_REGISTRATION=false
Environment=TICKGO_TRUST_PROXY=true
EnvironmentFile=-/etc/tickgo/server.env

ExecStart=/usr/local/bin/tickgo-server serve
Restart=on-failure
RestartSec=3s
TimeoutStopSec=15s

NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=/var/lib/tickgo
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
RestrictSUIDSGID=true
LockPersonality=true

[Install]
WantedBy=multi-user.target
EOF
  chmod 0644 "${SYSTEMD_DIR}/tickgo-server.service"

  if [[ "$ENABLE_BACKUP_TIMER" == "true" ]]; then
    cat >"${SYSTEMD_DIR}/tickgo-backup.service" <<'EOF'
[Unit]
Description=TickGo Online SQLite Backup
After=tickgo-server.service

[Service]
Type=oneshot
User=tickgo
Group=tickgo
Environment=TICKGO_DB_PATH=/var/lib/tickgo/tickgo-server.db
EnvironmentFile=-/etc/tickgo/server.env
ExecStart=/usr/local/bin/tickgo-server backup --dir /var/lib/tickgo/backups --keep 14
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=/var/lib/tickgo
EOF
    cat >"${SYSTEMD_DIR}/tickgo-backup.timer" <<'EOF'
[Unit]
Description=Daily TickGo SQLite Backup Timer

[Timer]
OnCalendar=*-*-* 03:30:00
RandomizedDelaySec=15m
Persistent=true

[Install]
WantedBy=timers.target
EOF
    chmod 0644 "${SYSTEMD_DIR}/tickgo-backup.service" "${SYSTEMD_DIR}/tickgo-backup.timer"
  fi
}

run_as_tickgo() {
  if command -v runuser >/dev/null 2>&1; then
    runuser -u tickgo -- "$@"
  else
    su -s /bin/sh tickgo -c '"$@"' -- sh "$@"
  fi
}

install_binary_mode() {
  require_root_for_binary
  if [[ "$DRY_RUN" != "true" ]]; then
    [[ "$(uname -s)" == "Linux" ]] || die "binary/systemd mode is supported on Linux hosts only"
    has_systemd || die "systemd is required for --mode binary"
  fi

  local arch asset bin_url sums_url
  arch="$(detect_linux_arch)"
  asset="tickgo-server-linux-${arch}"
  bin_url="$(release_asset_url "$asset")"
  sums_url="$(release_asset_url "SHA256SUMS.txt")"

  if [[ "$DRY_RUN" == "true" ]]; then
    log "[dry-run] Mode: binary (systemd), arch=${arch}"
    if [[ -n "$LOCAL_BINARY" ]]; then
      log "[dry-run] Install local binary '$LOCAL_BINARY' -> $BIN_DEST"
    else
      log "[dry-run] Download $bin_url + $sums_url, verify SHA256 -> $BIN_DEST"
    fi
    log "[dry-run] Ensure system user 'tickgo', $ENV_FILE (0640, preserved if exists), $DATA_DIR"
    log "[dry-run] Write systemd unit tickgo-server.service (backup timer: $ENABLE_BACKUP_TIMER) and restart"
    if [[ -n "$EMAIL" ]]; then
      log "[dry-run] Provision account '$EMAIL' via 'tickgo-server user create --password-stdin' (no plaintext password in $ENV_FILE)"
    fi
    return
  fi

  TMP_WORK="$(mktemp -d)"
  local staged_bin="$TMP_WORK/tickgo-server"
  if [[ -n "$LOCAL_BINARY" ]]; then
    cp "$LOCAL_BINARY" "$staged_bin"
    chmod 0755 "$staged_bin"
    log "Using local binary: $LOCAL_BINARY"
  else
    command -v curl >/dev/null 2>&1 || die "curl is required to download release artifacts"
    log "Downloading $asset ($VERSION) from GitHub Releases..."
    curl -fsSL --retry 3 -o "$staged_bin" "$bin_url"
    curl -fsSL --retry 3 -o "$TMP_WORK/SHA256SUMS.txt" "$sums_url"
    verify_checksum "$staged_bin" "$TMP_WORK/SHA256SUMS.txt" "$asset"
    chmod 0755 "$staged_bin"
  fi

  if ! getent group tickgo >/dev/null 2>&1; then
    groupadd --system tickgo
    log "Created system group 'tickgo'"
  fi
  if ! id -u tickgo >/dev/null 2>&1; then
    local nologin_shell="/usr/sbin/nologin"
    [[ -x "$nologin_shell" ]] || nologin_shell="/sbin/nologin"
    useradd --system -g tickgo --home-dir "$DATA_DIR" --shell "$nologin_shell" tickgo
    log "Created system user 'tickgo'"
  fi

  install -d -m 0750 -o root -g tickgo "$ENV_DIR"
  install -d -m 0700 -o tickgo -g tickgo "$DATA_DIR"

  if [[ ! -f "$ENV_FILE" ]]; then
    cat >"$ENV_FILE" <<EOF
# Managed initial config created by install-server.sh (preserved on future upgrades).
TICKGO_ADDR=127.0.0.1:${PORT}
TICKGO_DB_PATH=${DATA_DIR}/tickgo-server.db
TICKGO_ALLOW_REGISTRATION=${ALLOW_REGISTRATION}
TICKGO_TRUST_PROXY=${TRUST_PROXY}
EOF
    chown root:tickgo "$ENV_FILE"
    chmod 0640 "$ENV_FILE"
    log "Created $ENV_FILE (0640)"
  else
    log "Preserving existing $ENV_FILE"
  fi

  # Atomic binary swap so upgrades never leave a partially written executable.
  install -m 0755 "$staged_bin" "${BIN_DEST}.new"
  mv -f "${BIN_DEST}.new" "$BIN_DEST"

  write_systemd_units
  systemctl daemon-reload
  systemctl enable tickgo-server.service >/dev/null
  systemctl restart tickgo-server.service
  if [[ "$ENABLE_BACKUP_TIMER" == "true" ]]; then
    systemctl enable --now tickgo-backup.timer >/dev/null
  fi

  wait_for_binary_health

  if [[ -n "$EMAIL" ]]; then
    create_user_binary_mode "$EMAIL" "$PASSWORD"
  fi

  print_binary_summary
}

wait_for_binary_health() {
  local _attempt
  for _attempt in $(seq 1 30); do
    if "$BIN_DEST" healthcheck --env-file "$ENV_FILE" >/dev/null 2>&1; then
      log "Healthcheck passed: $("$BIN_DEST" healthcheck --env-file "$ENV_FILE")"
      return
    fi
    sleep 0.5
  done
  warn "Server did not become healthy within 15s; inspect: journalctl -u tickgo-server -n 50 --no-pager"
  exit 1
}

create_user_binary_mode() {
  local email="$1" password="$2"
  local db_path out rc=0
  db_path="$(read_env_key "$ENV_FILE" "TICKGO_DB_PATH")"
  [[ -n "$db_path" ]] || db_path="${DATA_DIR}/tickgo-server.db"
  out="$(printf '%s\n' "$password" | run_as_tickgo "$BIN_DEST" user create --env-file "$ENV_FILE" --db "$db_path" --email "$email" --password-stdin 2>&1)" || rc=$?
  if [[ "$rc" -eq 0 ]]; then
    log "$out"
  elif printf '%s' "$out" | grep -qi "already exists"; then
    log "Account $email already exists (unchanged)"
    GENERATED_PASSWORD="false"
  else
    die "failed to create account $email: $out"
  fi
}

print_binary_summary() {
  local eff_addr eff_db eff_port
  eff_addr="$(read_env_key "$ENV_FILE" "TICKGO_ADDR")"
  [[ -n "$eff_addr" ]] || eff_addr="127.0.0.1:${PORT}"
  eff_db="$(read_env_key "$ENV_FILE" "TICKGO_DB_PATH")"
  [[ -n "$eff_db" ]] || eff_db="${DATA_DIR}/tickgo-server.db"
  eff_port="${eff_addr##*:}"
  cat <<EOF

============================================================
TickGo Sync Server is running (systemd)
============================================================
  Version:   $("$BIN_DEST" --version)
  Listen:    ${eff_addr}
  Config:    ${ENV_FILE}
  Database:  ${eff_db}
  Status:    systemctl status tickgo-server
  Logs:      journalctl -u tickgo-server -f
EOF
  if [[ -n "$EMAIL" ]]; then
    printf '  Account:   %s\n' "$EMAIL"
    if [[ "$GENERATED_PASSWORD" == "true" ]]; then
      printf '  Password:  %s  (save this now; not stored in %s)\n' "$PASSWORD" "$ENV_FILE"
    fi
  fi
  if [[ -n "$DOMAIN" ]]; then
    printf '\nNext step (HTTPS/WSS reverse proxy for %s):\n' "$DOMAIN"
    printf '  Point DNS for %s to this server and proxy to 127.0.0.1:%s\n' "$DOMAIN" "$eff_port"
    printf '  Templates: deploy/caddy/Caddyfile or deploy/nginx/tickgo.conf\n'
  fi
  printf '============================================================\n'
}

uninstall_binary_mode() {
  require_root_for_binary
  if [[ "$DRY_RUN" == "true" ]]; then
    log "[dry-run] Stop/disable tickgo-server.service and tickgo-backup.timer"
    log "[dry-run] Remove systemd units and $BIN_DEST (preserving $DATA_DIR and $ENV_FILE)"
    return
  fi
  if has_systemd; then
    systemctl disable --now tickgo-backup.timer >/dev/null 2>&1 || true
    systemctl disable --now tickgo-server.service >/dev/null 2>&1 || true
    rm -f "${SYSTEMD_DIR}/tickgo-server.service" "${SYSTEMD_DIR}/tickgo-backup.service" "${SYSTEMD_DIR}/tickgo-backup.timer"
    systemctl daemon-reload
  fi
  rm -f "$BIN_DEST" "${BIN_DEST}.new"
  log "Removed tickgo-server binary and systemd units."
  log "Preserved database and config at $DATA_DIR and $ENV_FILE (delete manually if no longer needed)."
}

write_compose_file() {
  local dest="$1"
  local src="${BASH_SOURCE[0]:-}"
  local script_dir="" repo_compose=""
  if [[ -n "$src" ]]; then
    script_dir="$(cd "$(dirname "$src")" 2>/dev/null && pwd || true)"
    repo_compose="${script_dir}/../docker-compose.yml"
  fi
  if [[ -n "$repo_compose" && -f "$repo_compose" ]]; then
    if [[ "$repo_compose" -ef "$dest" ]]; then
      return
    fi
    cp "$repo_compose" "$dest"
    return
  fi

  command -v curl >/dev/null 2>&1 || die "curl is required to fetch docker-compose.yml"
  local ref="main"
  [[ "$VERSION" != "latest" ]] && ref="$VERSION"
  local url="https://raw.githubusercontent.com/${REPO}/${ref}/docker-compose.yml"
  log "Fetching docker-compose.yml from ${url}..."
  local tmp
  tmp="$(mktemp "${dest}.tmp.XXXXXX")"
  if ! curl -fsSL --retry 3 -o "$tmp" "$url"; then
    rm -f "$tmp"
    die "failed to download docker-compose.yml from $url"
  fi
  chmod 0644 "$tmp"
  mv -f "$tmp" "$dest"
}

read_env_key() {
  local file="$1" key="$2" raw
  raw="$(awk -v k="$key" '
    {
      line = $0
      sub(/\r$/, "", line)
      sub(/^[[:space:]]+/, "", line)
      if (line == "" || substr(line, 1, 1) == "#") next
      sub(/^export[[:space:]]+/, "", line)
      eq = index(line, "=")
      if (eq == 0) next
      name = substr(line, 1, eq - 1)
      sub(/[[:space:]]+$/, "", name)
      if (name != k) next
      val = substr(line, eq + 1)
      sub(/^[[:space:]]+/, "", val)
      sub(/[[:space:]]+$/, "", val)
      if (length(val) >= 2) {
        first = substr(val, 1, 1)
        last = substr(val, length(val), 1)
        if ((first == "\"" && last == "\"") || (first == "\047" && last == "\047")) {
          val = substr(val, 2, length(val) - 2)
          sub(/^[[:space:]]+/, "", val)
          sub(/[[:space:]]+$/, "", val)
        }
      }
      print val
      exit
    }
  ' "$file" 2>/dev/null || true)"
  printf '%s' "$raw"
}

upsert_env_key() {
  local file="$1" key="$2" val="$3" tmp
  tmp="$(mktemp "${file}.tmp.XXXXXX")"
  awk -v k="$key" -v v="$val" '
    BEGIN { found = 0 }
    {
      line = $0
      sub(/\r$/, "", line)
      if (line ~ ("^[[:space:]]*(export[[:space:]]+)?" k "=")) {
        print k "=" v
        found = 1
        next
      }
      print line
    }
    END { if (!found) print k "=" v }
  ' "$file" >"$tmp"
  chmod 0600 "$tmp"
  mv -f "$tmp" "$file"
}

install_docker_mode() {
  if [[ "$DRY_RUN" != "true" ]]; then
    has_docker_compose || die "'docker compose' is required for --mode docker"
  fi

  local image
  image="$(ghcr_image_ref)"
  local compose_file="${INSTALL_DIR}/docker-compose.yml"
  local env_path="${INSTALL_DIR}/.env"

  local effective_domain="$DOMAIN"
  if [[ -z "$effective_domain" && -f "$env_path" ]]; then
    effective_domain="$(read_env_key "$env_path" "TICKGO_DOMAIN")"
  fi
  local -a compose_args=(-f "$compose_file" --env-file "$env_path")
  [[ -n "$effective_domain" ]] && compose_args+=(--profile tls)

  if [[ "$DRY_RUN" == "true" ]]; then
    log "[dry-run] Mode: docker, dir=${INSTALL_DIR}, image=${image}"
    log "[dry-run] Write $compose_file and $env_path (0600, preserved if exists)"
    log "[dry-run] Run: docker compose ${compose_args[*]} pull && up -d"
    if [[ -n "$EMAIL" ]]; then
      log "[dry-run] Provision account '$EMAIL' via 'docker exec -i tickgo-server tickgo-server user create --password-stdin' (no plaintext password in $env_path)"
    fi
    return
  fi

  if ! mkdir -p "$INSTALL_DIR" 2>/dev/null; then
    die "cannot create directory '$INSTALL_DIR' (permission denied; re-run with sudo or pass --dir \"\$HOME/tickgo\")"
  fi
  write_compose_file "$compose_file"

  if [[ ! -f "$env_path" ]]; then
    cat >"$env_path" <<EOF
# Managed initial config created by install-server.sh (preserved on future upgrades).
TICKGO_IMAGE=${image}
TICKGO_ALLOW_REGISTRATION=${ALLOW_REGISTRATION}
TICKGO_TRUST_PROXY=${TRUST_PROXY}
TICKGO_BIND_HOST=127.0.0.1
TICKGO_PORT=${PORT}
TICKGO_DOMAIN=${DOMAIN}
TICKGO_ADMIN_EMAIL=
TICKGO_ADMIN_PASSWORD=
TICKGO_JWT_SECRET=
TZ=UTC
EOF
    chmod 0600 "$env_path"
    log "Created $env_path (0600)"
  else
    log "Preserving existing $env_path"
    if [[ "$VERSION_EXPLICIT" == "true" ]]; then
      upsert_env_key "$env_path" "TICKGO_IMAGE" "$image"
      log "Updated TICKGO_IMAGE to $image in $env_path"
    fi
    if [[ -n "$DOMAIN" ]]; then
      upsert_env_key "$env_path" "TICKGO_DOMAIN" "$DOMAIN"
      log "Updated TICKGO_DOMAIN to $DOMAIN in $env_path"
    fi
  fi

  docker compose "${compose_args[@]}" pull
  docker compose "${compose_args[@]}" up -d

  wait_for_docker_health "$compose_file" "$env_path"

  if [[ -n "$EMAIL" ]]; then
    create_user_docker_mode "$compose_file" "$env_path" "$EMAIL" "$PASSWORD"
  fi

  DOMAIN="$effective_domain"
  print_docker_summary "$compose_file" "$env_path" "$image"
}

wait_for_docker_health() {
  local compose_file="$1" env_path="$2" _attempt
  for _attempt in $(seq 1 40); do
    if docker compose -f "$compose_file" --env-file "$env_path" exec -T tickgo-server tickgo-server healthcheck >/dev/null 2>&1; then
      log "Container healthcheck passed"
      return
    fi
    sleep 0.5
  done
  warn "Container did not become healthy within 20s; inspect: docker compose -f $compose_file logs --tail 50"
  exit 1
}

create_user_docker_mode() {
  local compose_file="$1" env_path="$2" email="$3" password="$4"
  local out rc=0
  out="$(printf '%s\n' "$password" | docker compose -f "$compose_file" --env-file "$env_path" exec -T tickgo-server tickgo-server user create --email "$email" --password-stdin 2>&1)" || rc=$?
  if [[ "$rc" -eq 0 ]]; then
    log "$out"
  elif printf '%s' "$out" | grep -qi "already exists"; then
    log "Account $email already exists (unchanged)"
    GENERATED_PASSWORD="false"
  else
    die "failed to create account $email: $out"
  fi
}

print_docker_summary() {
  local compose_file="$1" env_path="$2" fallback_image="$3"
  local eff_image eff_port
  eff_image="$(read_env_key "$env_path" "TICKGO_IMAGE")"
  [[ -n "$eff_image" ]] || eff_image="$fallback_image"
  eff_port="$(read_env_key "$env_path" "TICKGO_PORT")"
  [[ -n "$eff_port" ]] || eff_port="$PORT"
  cat <<EOF

============================================================
TickGo Sync Server is running (Docker Compose)
============================================================
  Image:     ${eff_image}
  Directory: ${INSTALL_DIR}
  Config:    ${env_path}
EOF
  if [[ -n "$DOMAIN" ]]; then
    printf '  Sync URL:  https://%s\n' "$DOMAIN"
  else
    printf '  Listen:    http://127.0.0.1:%s (put Caddy/Nginx/Cloudflare Tunnel in front for HTTPS)\n' "$eff_port"
  fi
  if [[ -n "$EMAIL" ]]; then
    printf '  Account:   %s\n' "$EMAIL"
    if [[ "$GENERATED_PASSWORD" == "true" ]]; then
      printf '  Password:  %s  (save this now; not stored in %s)\n' "$PASSWORD" "$env_path"
    fi
  fi
  printf '  Logs:      docker compose -f %s logs -f\n' "$compose_file"
  printf '============================================================\n'
}

uninstall_docker_mode() {
  local compose_file="${INSTALL_DIR}/docker-compose.yml"
  local env_path="${INSTALL_DIR}/.env"
  if [[ "$DRY_RUN" == "true" ]]; then
    log "[dry-run] Stop containers in $INSTALL_DIR via 'docker compose --profile tls down' (preserving volumes and $env_path)"
    return
  fi
  has_docker_compose || die "'docker compose' is required to uninstall docker mode"
  if [[ -f "$compose_file" ]]; then
    local -a args=(-f "$compose_file" --profile tls)
    [[ -f "$env_path" ]] && args+=(--env-file "$env_path")
    docker compose "${args[@]}" down
    log "Stopped and removed containers (Docker volumes and $env_path preserved)."
  else
    log "No docker-compose.yml found in $INSTALL_DIR; nothing to stop."
  fi
}

main() {
  parse_args "$@"
  validate_inputs
  resolve_mode
  prepare_password_if_needed

  if [[ "$UNINSTALL" == "true" ]]; then
    if [[ "$MODE" == "binary" ]]; then
      uninstall_binary_mode
    else
      uninstall_docker_mode
    fi
    return
  fi

  if [[ "$MODE" == "binary" ]]; then
    install_binary_mode
  else
    install_docker_mode
  fi
}

main "$@"
