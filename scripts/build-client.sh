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
    *)
      EXTRA_ARGS+=("$1")
      shift
      ;;
  esac
done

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
