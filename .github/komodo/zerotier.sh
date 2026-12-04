#!/bin/bash
set -euo pipefail
umask 077
state="${RUNNER_TEMP:?}/komodo-zerotier"
container="komodo-zt-${GITHUB_RUN_ID:?}-${GITHUB_RUN_ATTEMPT:?}-${GITHUB_JOB:?}"
case "${1:-}" in
  up)
    : "${ZT_NETWORK_ID:?}" "${ZT_GATEWAY_IP:?}" "${ZT_CLIENT_IP:?}" "${ZT_NODE_ID:?}" "${ZT_CLIENT_IMAGE:?}" "${ZEROTIER_IDENTITY:?}"
    [[ "$ZEROTIER_IDENTITY" =~ ^[0-9a-f]{10}:0:[0-9a-f]{128}:[0-9a-f]{128}$ ]] || { echo 'Invalid ZeroTier repository Secret' >&2; exit 1; }
    [[ "${ZEROTIER_IDENTITY%%:*}" == "$ZT_NODE_ID" ]] || { echo 'ZeroTier Secret belongs to another project' >&2; exit 1; }
    test ! -e "$state"
    mkdir -m 700 "$state" "$state/networks.d"
    printf '%s\n' "$ZEROTIER_IDENTITY" > "$state/identity.secret"
    printf '%s\n' "${ZEROTIER_IDENTITY%:*}" > "$state/identity.public"
    unset ZEROTIER_IDENTITY
    printf '%s\n' 'allowManaged=1' 'allowGlobal=0' 'allowDefault=0' 'allowDNS=0' > "$state/networks.d/$ZT_NETWORK_ID.local.conf"
    touch "$state/networks.d/$ZT_NETWORK_ID.conf"
    docker pull "$ZT_CLIENT_IMAGE" > /dev/null
    docker run --detach --name "$container" --network host --cap-add NET_ADMIN --device /dev/net/tun --security-opt no-new-privileges:true \
      --volume "$state:/var/lib/zerotier-one" --entrypoint /usr/sbin/zerotier-one "$ZT_CLIENT_IMAGE" > /dev/null
    ready=false
    for attempt in $(seq 1 90); do
      if docker exec "$container" zerotier-cli -j listnetworks 2>/dev/null | jq -e --arg id "$ZT_NETWORK_ID" --arg ip "$ZT_CLIENT_IP/24" 'any(.[]; .id == $id and .status == "OK" and (.assignedAddresses | index($ip)))' > /dev/null; then
        ready=true
        break
      fi
      sleep 2
    done
    [[ "$ready" == true ]] || { echo 'ZeroTier node is not authorized at its expected address' >&2; exit 1; }
    ip -4 route get "$ZT_GATEWAY_IP" | grep -Eq ' dev zt[a-z0-9]+ ' || { echo 'Komodo route does not use ZeroTier' >&2; exit 1; }
    echo "Authorized project network node $ZT_NODE_ID at $ZT_CLIENT_IP; checking private TLS gateway"
    ready=false
    for attempt in $(seq 1 60); do
      if code=$(curl --noproxy '*' --silent --output /dev/null --cacert "$GITHUB_WORKSPACE/.github/komodo/deployment-ca.crt" --max-time 5 --request POST --header 'Content-Type: application/json' --data '{}' --write-out '%{http_code}' "https://$ZT_GATEWAY_IP:9443/read/GetVersion") && [[ "$code" == 401 ]]; then
        ready=true
        break
      fi
      sleep 2
    done
    if [[ "$ready" != true ]]; then
      docker exec "$container" zerotier-cli listpeers
      curl --noproxy '*' --silent --show-error --output /dev/null --cacert "$GITHUB_WORKSPACE/.github/komodo/deployment-ca.crt" --connect-timeout 5 --max-time 10 --request POST --header 'Content-Type: application/json' --data '{}' --write-out 'Gateway HTTP=%{http_code}\n' "https://$ZT_GATEWAY_IP:9443/read/GetVersion" || true
      echo 'Komodo private TLS gateway is not ready' >&2
      exit 1
    fi
    echo 'Project ZeroTier connection ready; no Central management token used'
    ;;
  down)
    docker rm --force "$container" > /dev/null 2>&1 || true
    # Resolve and verify the exact task directory before deleting credential files.
    [[ "$state" == "$RUNNER_TEMP/komodo-zerotier" && "$RUNNER_TEMP" == /* && "$RUNNER_TEMP" != / ]] || exit 64
    sudo rm -rf -- "$state"
    ;;
  *) echo 'Expected up or down' >&2; exit 64 ;;
esac
