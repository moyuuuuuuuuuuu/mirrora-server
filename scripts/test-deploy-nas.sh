#!/bin/sh
# Run in an isolated container with no Docker executable or production env:
# docker run --rm -v "$PWD:/src:ro" -w /src golang:1.25-bookworm sh scripts/test-deploy-nas.sh
set -eu
fixture_dir=$(mktemp -d)
trap 'rm -rf "$fixture_dir"' EXIT
mkdir "$fixture_dir/bin"
export PATH="$fixture_dir/bin:$PATH"
export MIRRORA_TEST_LOG="$fixture_dir/log"
export MIRRORA_TEST_ORIGIN=https://fixture.bj.bcebos.com
: > "$fixture_dir/test.env"
cat > "$fixture_dir/bin/docker-compose" <<'MOCK'
#!/bin/sh
printf '%s\n' "$*" >> "$MIRRORA_TEST_LOG"
case "$*" in
  *'config --quiet'*) exit 0;;
  *'build --pull cutout server'*) [ "${MIRRORA_TEST_FAIL:-}" != build ]; exit $?;;
  *'--entrypoint sh server'*) printf '%s' "$MIRRORA_TEST_ORIGIN"; exit 0;;
  *'--entrypoint mirror-sync-static'*)
    asset_dir=
    for arg in "$@"; do
      case "$arg" in *:/assets:ro) asset_dir=${arg%:/assets:ro};; esac
    done
    [ -n "$asset_dir" ] && [ -f "$asset_dir/static/fixture.txt" ] || exit 1
    # A root-run test must check mode bits, not root's ability to read files.
    [ -z "$(find "$asset_dir" -type d ! -perm -005 -print)" ] || exit 1
    [ -z "$(find "$asset_dir" -type f ! -perm -004 -print)" ] || exit 1
    [ -z "$(find "$asset_dir" -perm -002 -print)" ] || exit 1
    [ "${MIRRORA_TEST_FAIL:-}" != static ]; exit $?;;
  *'--entrypoint mirror-private-assets'*) [ "${MIRRORA_TEST_FAIL:-}" != private ]; exit $?;;
esac
MOCK
cat > "$fixture_dir/bin/docker" <<'MOCK'
#!/bin/sh
printf 'docker %s\n' "$*" >> "$MIRRORA_TEST_LOG"
case "$1" in
  create) echo fixture-container;;
  cp)
    mkdir -p "$3/static"
    printf 'public build asset\n' > "$3/static/fixture.txt"
    chmod 700 "$3" "$3/static"
    chmod 600 "$3/static/fixture.txt";;
esac
MOCK
chmod +x "$fixture_dir/bin/"*
run_case() {
 expected=$1
 : > "$MIRRORA_TEST_LOG"
 status=0
 sh scripts/deploy-nas.sh "$fixture_dir/test.env" "${2:-}" > "$fixture_dir/output" 2>&1 || status=$?
 if [ "$expected" = success ] && [ "$status" -ne 0 ]; then cat "$fixture_dir/output"; exit 1; fi
 if [ "$expected" = failure ] && [ "$status" -eq 0 ]; then echo 'Expected deployment to fail' >&2; exit 1; fi
}
run_case success --check
[ "$(wc -l < "$MIRRORA_TEST_LOG")" -eq 1 ]
export MIRRORA_TEST_FAIL=build
run_case failure
! grep -q 'stop server\|up -d' "$MIRRORA_TEST_LOG"
export MIRRORA_TEST_FAIL=static
run_case failure
! grep -q 'stop server\|up -d' "$MIRRORA_TEST_LOG"
grep -q 'docker rm -f fixture-container' "$MIRRORA_TEST_LOG"
export MIRRORA_TEST_FAIL=private
run_case failure
grep -q 'stop server' "$MIRRORA_TEST_LOG"
! grep -q 'up -d' "$MIRRORA_TEST_LOG"
export MIRRORA_TEST_FAIL=
run_case success
grep -q 'build --pull cutout server' "$MIRRORA_TEST_LOG"
sync_line=$(grep -n -- '--entrypoint mirror-sync-static' "$MIRRORA_TEST_LOG" | cut -d: -f1)
stop_line=$(grep -n 'stop server' "$MIRRORA_TEST_LOG" | cut -d: -f1)
private_line=$(grep -n -- '--entrypoint mirror-private-assets' "$MIRRORA_TEST_LOG" | cut -d: -f1)
up_line=$(grep -n 'up -d' "$MIRRORA_TEST_LOG" | cut -d: -f1)
[ "$sync_line" -lt "$stop_line" ] && [ "$stop_line" -lt "$private_line" ] && [ "$private_line" -lt "$up_line" ]
export MIRRORA_TEST_ORIGIN=
run_case success
! grep -q 'mirror-sync-static' "$MIRRORA_TEST_LOG"
echo 'Deployment mock tests passed: validation, non-root asset permissions, build/upload failures, privacy failure, cutover order, local static assets.'
