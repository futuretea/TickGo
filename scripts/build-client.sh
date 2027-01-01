#!/usr/bin/env bash
set -euo pipefail

# Build the TickGo desktop client while staging the companion CLI binary into
# resources/<goos>-<goarch>/ so `mygo build` bundles, signs, and packages it
# alongside libSqlitecore into the app bundle / installer.
#
# Non-macOS targets use `tickgo-cli[.exe]` to avoid colliding with mygo's
# case-insensitive reserved executable names (`tickgo` on Linux, `TickGo.exe` on Windows).

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${ROOT_DIR}"

detect_default_platform() {
  local goos goarch
  case "$(uname -s)" in
    Darwin) goos="darwin" ;;
    Linux) goos="linux" ;;
    MINGW*|MSYS*|CYGWIN*) goos="windows" ;;
    *) echo "Unsupported host OS: $(uname -s)" >&2; exit 1 ;;
  esac
  case "$(uname -m)" in
    arm64|aarch64) goarch="arm64" ;;
    x86_64|amd64) goarch="amd64" ;;
    *) echo "Unsupported host arch: $(uname -m)" >&2; exit 1 ;;
  esac
  printf '%s/%s' "${goos}" "${goarch}"
}

detect_config_version() {
  local ver
  ver="$(sed -n 's/^[[:space:]]*version:[[:space:]]*"\([^"]*\)".*/\1/p' mygo.config.ts | head -n 1)"
  printf '%s' "${ver:-0.1.0}"
}

PLATFORM="${TICKGO_PLATFORM:-$(detect_default_platform)}"
VERSION="${TICKGO_VERSION:-$(detect_config_version)}"
OUT_DIR="${TICKGO_OUT:-build}"
SIGN_IDENTITY="${TICKGO_SIGN_IDENTITY:-}"
HAS_SIGN_FLAG=0
HAS_SKIP_DMG=0
LOCAL_SELF_SIGN_IDENTITY=""
EXTRA_ARGS=()

while (($# > 0)); do
  case "$1" in
    -h|--help)
      exec ./node_modules/.bin/mygo build "$1"
      ;;
    -platform|--platform)
      [[ $# -ge 2 ]] || { echo "Missing value for $1" >&2; exit 2; }
      PLATFORM="$2"
      shift 2
      ;;
    -platform=*|--platform=*)
      PLATFORM="${1#*=}"
      shift
      ;;
    -version|--version)
      [[ $# -ge 2 ]] || { echo "Missing value for $1" >&2; exit 2; }
      VERSION="$2"
      shift 2
      ;;
    -version=*|--version=*)
      VERSION="${1#*=}"
      shift
      ;;
    -o|--o)
      [[ $# -ge 2 ]] || { echo "Missing value for $1" >&2; exit 2; }
      OUT_DIR="$2"
      shift 2
      ;;
    -o=*|--o=*)
      OUT_DIR="${1#*=}"
      shift
      ;;
    -sign|--sign)
      [[ $# -ge 2 ]] || { echo "Missing value for $1" >&2; exit 2; }
      HAS_SIGN_FLAG=1
      EXTRA_ARGS+=("$1" "$2")
      shift 2
      ;;
    -sign=*|--sign=*)
      HAS_SIGN_FLAG=1
      EXTRA_ARGS+=("$1")
      shift
      ;;
    -skip-dmg|--skip-dmg)
      HAS_SKIP_DMG=1
      EXTRA_ARGS+=("$1")
      shift
      ;;
    *)
      EXTRA_ARGS+=("$1")
      shift
      ;;
  esac
done

detect_local_sign_identity() {
  if [[ "$(uname -s)" != "Darwin" ]]; then
    return 0
  fi
  local default_name="TickGo Local Dev"
  local identities line matches=0
  local re='^[[:space:]]*[0-9]+\)[[:space:]]+[0-9A-Fa-f]{40}[[:space:]]+"([^"]+)"'
  identities="$(security find-identity -v -p codesigning 2>/dev/null || true)"
  while IFS= read -r line; do
    if [[ "${line}" =~ ${re} && "${BASH_REMATCH[1]}" == "${default_name}" ]]; then
      matches=$((matches + 1))
    fi
  done <<< "${identities}"
  if [[ "${matches}" -eq 1 ]]; then
    printf '%s' "${default_name}"
  elif [[ "${matches}" -gt 1 ]]; then
    echo "[build-client] Warning: multiple \"${default_name}\" code-signing identities found; set TICKGO_SIGN_IDENTITY or -sign to disambiguate." >&2
  fi
}

is_apple_team_identity() {
  case "$1" in
    "Developer ID Application:"*|"Apple Development:"*|"Mac Developer:"*) return 0 ;;
    *) return 1 ;;
  esac
}

if [[ "${HAS_SIGN_FLAG}" == "0" && ",${PLATFORM//[[:space:]]/}," == *",darwin"* ]]; then
  if [[ -z "${SIGN_IDENTITY//[[:space:]]/}" ]]; then
    SIGN_IDENTITY="$(detect_local_sign_identity)"
  fi
  if [[ -n "${SIGN_IDENTITY//[[:space:]]/}" ]]; then
    if [[ "${SIGN_IDENTITY}" == "-" ]] || is_apple_team_identity "${SIGN_IDENTITY}"; then
      echo "[build-client] Using macOS signing identity: ${SIGN_IDENTITY}"
      EXTRA_ARGS+=("-sign" "${SIGN_IDENTITY}")
    else
      # Self-signed local certs have TeamIdentifier=not set; mygo build's --options runtime
      # enables Hardened Runtime Library Validation which blocks dlopen(libSqlitecore.dylib).
      # Build ad-hoc first, then re-sign the .app bundle directly without --options runtime.
      LOCAL_SELF_SIGN_IDENTITY="${SIGN_IDENTITY}"
      echo "[build-client] Using local self-signed macOS identity (no hardened runtime): ${LOCAL_SELF_SIGN_IDENTITY}"
      EXTRA_ARGS+=("-sign" "-")
      if [[ "${HAS_SKIP_DMG}" == "0" ]]; then
        EXTRA_ARGS+=("-skip-dmg")
      fi
    fi
  fi
fi

if [[ -z "${PLATFORM//[[:space:]]/}" ]]; then
  echo "Invalid build platform: cannot be empty" >&2
  exit 2
fi
if [[ ! "${VERSION}" =~ ^[0-9A-Za-z][0-9A-Za-z._+-]*$ ]]; then
  echo "Invalid build version: ${VERSION}" >&2
  exit 2
fi

STAGED_FILES=()
STAGED_DIRS=()
cleanup() {
  local f d
  for f in ${STAGED_FILES[@]+"${STAGED_FILES[@]}"}; do
    [[ -n "${f}" && -e "${f}" ]] && rm -f -- "${f}"
  done
  for d in ${STAGED_DIRS[@]+"${STAGED_DIRS[@]}"}; do
    [[ -n "${d}" && -d "${d}" ]] && rmdir "${d}" 2>/dev/null || true
  done
}
trap cleanup EXIT

stage_cli() {
  local goos="$1" goarch="$2"
  local bin_name
  case "${goos}" in
    darwin) bin_name="tickgo" ;;
    linux) bin_name="tickgo-cli" ;;
    windows) bin_name="tickgo-cli.exe" ;;
    *) return 0 ;;
  esac
  local dir="${ROOT_DIR}/resources/${goos}-${goarch}"
  local out="${dir}/${bin_name}"
  if [[ ! -d "${dir}" ]]; then
    mkdir -p "${dir}"
    STAGED_DIRS+=("${dir}")
  fi
  STAGED_FILES+=("${out}")
  echo "[build-client] Building bundled CLI (${goos}/${goarch}, v${VERSION}) -> ${out}"
  GOOS="${goos}" GOARCH="${goarch}" go build -trimpath \
    -ldflags="-s -w -X github.com/futuretea/tickgo/internal/client/cli.Version=${VERSION}" \
    -o "${out}" ./cmd/tickgo
  chmod 0755 "${out}"
}

IFS=',' read -r -a TARGET_PLATFORMS <<< "${PLATFORM}"
for target in ${TARGET_PLATFORMS[@]+"${TARGET_PLATFORMS[@]}"}; do
  target="${target//[[:space:]]/}"
  [[ -n "${target}" ]] || continue
  goos_part="${target%%/*}"
  goarch_part="${target#*/}"
  if [[ "${goarch_part}" == "${target}" ]]; then
    goarch_part=""
  fi
  case "${goos_part}" in
    darwin)
      if [[ "${goarch_part}" == "universal" ]]; then
        stage_cli darwin arm64
        stage_cli darwin amd64
      else
        stage_cli darwin "${goarch_part:-arm64}"
      fi
      ;;
    linux|windows)
      stage_cli "${goos_part}" "${goarch_part:-amd64}"
      ;;
    *)
      # Mobile targets (ios / android) do not ship a local CLI binary.
      ;;
  esac
done

echo "[build-client] Running mygo build -platform ${PLATFORM} -version ${VERSION} -o ${OUT_DIR} ${EXTRA_ARGS[*]:-}"
./node_modules/.bin/mygo build \
  -platform "${PLATFORM}" \
  -version "${VERSION}" \
  -o "${OUT_DIR}" \
  ${EXTRA_ARGS[@]+"${EXTRA_ARGS[@]}"}

resign_local_darwin_app() {
  local app_dir="$1"
  local identity="$2"
  [[ -d "${app_dir}" ]] || return 0
  echo "[build-client] Re-signing ${app_dir} with ${identity} (no hardened runtime)"
  local res_file
  for res_file in "${app_dir}/Contents/Resources/libSqlitecore.dylib" "${app_dir}/Contents/Resources/tickgo"; do
    if [[ -e "${res_file}" ]]; then
      codesign --force --sign "${identity}" "${res_file}"
    fi
  done
  codesign --force --sign "${identity}" "${app_dir}"
  codesign --verify --deep --strict "${app_dir}"
}

if [[ -n "${LOCAL_SELF_SIGN_IDENTITY}" && "$(uname -s)" == "Darwin" ]]; then
  for target in ${TARGET_PLATFORMS[@]+"${TARGET_PLATFORMS[@]}"}; do
    target="${target//[[:space:]]/}"
    [[ "${target}" == darwin* ]] || continue
    goarch_part="${target#*/}"
    if [[ "${goarch_part}" == "${target}" || -z "${goarch_part}" ]]; then
      goarch_part="arm64"
    fi
    resign_local_darwin_app "${OUT_DIR}/darwin-${goarch_part}/TickGo.app" "${LOCAL_SELF_SIGN_IDENTITY}"
  done
fi
