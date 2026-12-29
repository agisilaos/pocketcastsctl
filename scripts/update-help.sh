#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT_DIR="${ROOT_DIR}/docs/help"
SNAPSHOT_LIST="${ROOT_DIR}/scripts/help-snapshots.txt"
check=0

usage() {
  cat <<USAGE
Usage: $(basename "$0") [--check] [--out-dir <path>]

Generate help snapshots listed in scripts/help-snapshots.txt into docs/help.
  --check           Check for stale, missing, or unregistered snapshots without writing.
  --out-dir <path>  Use another snapshot directory (relative to the caller's directory).
USAGE
}

die() {
  echo "error: $*" >&2
  exit 1
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --check)
      check=1
      shift
      ;;
    --out-dir)
      [[ -n "${2:-}" && "${2:-}" != -* ]] || { echo "error: --out-dir requires a path" >&2; usage >&2; exit 2; }
      OUT_DIR="$2"
      [[ "$OUT_DIR" == /* ]] || OUT_DIR="$PWD/$OUT_DIR"
      while [[ "$OUT_DIR" != / && "$OUT_DIR" == */ ]]; do OUT_DIR="${OUT_DIR%/}"; done
      shift 2
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "error: unknown arg: $1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

# Validate the entire registry before building or writing any snapshot.
export LC_ALL=C
help_pattern='^help( [a-z][a-z0-9-]*)*$'
files=()
commands=()
while IFS= read -r line || [[ -n "${line:-}" ]]; do
  [[ -z "${line}" || "${line}" =~ ^# ]] && continue
  [[ "${line}" == *$'\t'* ]] || die "invalid help snapshot entry: expected filename<TAB>command"
  file="${line%%$'\t'*}"
  command="${line#*$'\t'}"
  [[ "${file}" =~ ^[a-zA-Z0-9_-]+\.txt$ ]] || die "invalid help snapshot filename: ${file}"
  [[ "$command" =~ $help_pattern ]] || die "invalid help snapshot command for $file"
  # macOS destinations often fold case even when the source checkout does not.
  shopt -s nocasematch
  for ((j=0; j<${#files[@]}; j++)); do
    [[ "$file" != "${files[$j]}" ]] || die "duplicate help snapshot filename: $file"
    [[ "$command" != "${commands[$j]}" ]] || die "duplicate help snapshot command: $command"
  done
  shopt -u nocasematch
  files+=("${file}")
  commands+=("${command}")
done < "${SNAPSHOT_LIST}"
[[ ${#files[@]} -gt 0 ]] || die "help snapshot registry is empty"

# Do not silently preserve or delete files outside the registry, even on update.
check_destination() {
  local path registered file
  [[ ! -L "$OUT_DIR" ]] || die "help snapshot directory is a symlink: $OUT_DIR"
  [[ ! -e "$OUT_DIR" || -d "$OUT_DIR" ]] || die "expected a directory: $OUT_DIR"
  for path in "${OUT_DIR}"/* "${OUT_DIR}"/.[!.]* "${OUT_DIR}"/..?*; do
    [[ -e "${path}" || -L "${path}" ]] || continue
    registered=0
    for file in "${files[@]}"; do
      [[ "${path##*/}" != "${file}" ]] || registered=1
    done
    [[ "${registered}" -eq 1 ]] || die "unregistered help snapshot: ${path}; add it to scripts/help-snapshots.txt or remove it"
    [[ ! -L "${path}" ]] || die "help snapshot is a symlink: ${path}"
    [[ -f "${path}" ]] || die "help snapshot is not a file: ${path}"
  done
}
check_destination

work="$(mktemp -d)"
trap 'rm -rf "${work}"' EXIT
mkdir "$work/home"
BIN_PATH="${work}/pocketcastsctl-help"
(cd "${ROOT_DIR}" && go build -o "${BIN_PATH}" ./cmd/pocketcastsctl)

# Keep build tooling on the caller's PATH, then isolate CLI configuration.
export HOME="$work/home" PATH=/usr/bin:/bin POCKETCASTS_CONFIG="$work/config.json"
unset POCKETCASTS_BROWSER POCKETCASTS_BROWSER_APP POCKETCASTS_URL_CONTAINS
unset POCKETCASTS_API_BASE_URL POCKETCASTS_ACCESS_TOKEN

# Only run entries from the validated registry. Abort if it changed during build.
i=0
while IFS= read -r line || [[ -n "${line:-}" ]]; do
  [[ -z "$line" || "$line" =~ ^# ]] && continue
  [[ "$i" -lt "${#files[@]}" && "$line" == "${files[$i]}"$'\t'"${commands[$i]}" ]] || die "help registry changed during build"
  read -r -a cmd_args <<< "${commands[$i]}"
  file="${files[$i]}"
  "$BIN_PATH" "${cmd_args[@]}" > "$work/$file" 2>&1
  [[ -s "$work/$file" ]] || die "empty help output for $file"
  i=$((i + 1))
done < "${SNAPSHOT_LIST}"
[[ "$i" -eq "${#files[@]}" ]] || die "help registry changed during build"

# Recheck after compilation and capture, before any comparison or publication.
check_destination
if [[ ${check} -eq 1 ]]; then
  drift=0
  for file in "${files[@]}"; do
    if ! diff -u "${OUT_DIR}/${file}" "${work}/${file}"; then
      echo "help output drift detected in ${file}; snapshot is stale or missing" >&2
      drift=1
    fi
  done
  if [[ $drift -ne 0 ]]; then
    printf 'run: scripts/update-help.sh --out-dir %q\n' "$OUT_DIR" >&2
    exit 1
  fi
  echo "help snapshots are up to date"
else
  mkdir -p "${OUT_DIR}"
  for file in "${files[@]}"; do
    # Replace the directory entry instead of writing through a link
    # introduced while the help binary was building.
    mv -f "${work}/${file}" "${OUT_DIR}/"
  done
  echo "Updated help snapshots in ${OUT_DIR}"
fi
