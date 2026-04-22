#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd -- "$SCRIPT_DIR/.." && pwd)"

if [[ -f "$REPO_ROOT/.env" ]]; then
  set -a
  # shellcheck disable=SC1091
  source "$REPO_ROOT/.env"
  set +a
fi

PROJECT_NAME="${COMPOSE_PROJECT_NAME:-$(basename "$REPO_ROOT")}" 
NETWORK_NAME="${PROJECT_NAME}_app-network"
PROXY_URL="${PROXY_URL:-http://gateway:8000}"
ADMIN_URL="${ADMIN_URL:-http://gateway:8001}"
CURL_IMAGE="${CURL_IMAGE:-curlimages/curl:8.7.1}"

pass() { echo "[PASS] $1"; }
fail() { echo "[FAIL] $1"; exit 1; }

curl_net() {
  docker run --rm --network "$NETWORK_NAME" "$CURL_IMAGE" "$@"
}

check_json_health() {
  local name="$1"
  local url="$2"
  local body

  body="$(curl_net -fsS "$url")" || fail "$name health request failed ($url)"
  [[ "$body" == *'"status":"ok"'* || "$body" == *'"status": "ok"'* ]] || fail "$name health unexpected body: $body"
  pass "$name health"
}

docker network inspect "$NETWORK_NAME" >/dev/null 2>&1 || fail "network $NETWORK_NAME not found (run docker compose up -d first)"

echo "Using Kong proxy: $PROXY_URL"
echo "Using Kong admin: $ADMIN_URL"
echo "Using Docker network: $NETWORK_NAME"

# 1) Core services direct health checks
check_json_health "ordering" "http://ordering:5000/health"
check_json_health "payment" "http://payment:5000/health"
check_json_health "inventory" "http://inventory:5000/health"
check_json_health "billing" "http://billing:5000/health"
check_json_health "customer" "http://customer:5000/health"
check_json_health "notification" "http://notification:5000/health"

# 2) Kong admin reachable
curl_net -fsS "$ADMIN_URL/" >/dev/null || fail "kong admin not reachable"
pass "kong admin reachable"

# 3) Kong proxy health routes
check_json_health "kong->ordering" "$PROXY_URL/api/orders/health"
check_json_health "kong->billing" "$PROXY_URL/api/invoices/health"
check_json_health "kong->customer" "$PROXY_URL/api/customers/health"

# 4) Correlation header passthrough check
corr_header="$(curl_net -isS "$PROXY_URL/api/orders/health" | tr -d '\r' | grep -i '^X-Correlation-ID:' || true)"
[[ -n "$corr_header" ]] || fail "missing X-Correlation-ID header from gateway response"
pass "correlation id header present"

echo "Gateway smoke test completed successfully."
