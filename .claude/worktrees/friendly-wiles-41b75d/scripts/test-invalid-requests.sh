#!/usr/bin/env bash
# Test: Input validation — bad payloads, missing fields, unknown resources
set -euo pipefail

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd -- "$SCRIPT_DIR/.." && pwd)"

if [[ -f "$REPO_ROOT/.env" ]]; then
  set -a; source "$REPO_ROOT/.env"; set +a
fi

PROJECT_NAME="${COMPOSE_PROJECT_NAME:-$(basename "$REPO_ROOT")}"
NETWORK_NAME="${PROJECT_NAME}_app-network"
ORDERING_URL="${ORDERING_URL:-http://ordering:5000}"
CURL_IMAGE="${CURL_IMAGE:-curlimages/curl:8.7.1}"

GREEN='\033[0;32m'; RED='\033[0;31m'; YELLOW='\033[1;33m'; NC='\033[0m'
pass() { echo -e "${GREEN}[PASS]${NC} $1"; }
fail() { echo -e "${RED}[FAIL]${NC} $1"; exit 1; }
info() { echo -e "${YELLOW}[INFO]${NC} $1"; }

curl_net() { docker run --rm --network "$NETWORK_NAME" "$CURL_IMAGE" "$@"; }

assert_status() {
  local label="$1" expected="$2" actual="$3"
  [[ "$actual" == "$expected" ]] || fail "$label: expected HTTP $expected, got $actual"
  pass "$label → HTTP $expected"
}

docker network inspect "$NETWORK_NAME" >/dev/null 2>&1 \
  || fail "Network $NETWORK_NAME not found — run: docker compose up -d"

echo "========================================"
echo " Invalid Request Tests"
echo "========================================"

# ── POST /orders — field validation ──────────────────────────────────────
echo ""
info "POST /orders — missing customerId"
CODE=$(curl_net -s -o /dev/null -w "%{http_code}" -X POST \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: invalid-$(date +%s%N)-1" \
  -d '{"items":[{"sku":"sku_iphone_15","quantity":1,"unitPrice":{"amount":250000,"currency":"VND"}}],"total":{"amount":250000,"currency":"VND"}}' \
  "$ORDERING_URL/orders")
assert_status "missing customerId" "400" "$CODE"

info "POST /orders — empty items array"
CODE=$(curl_net -s -o /dev/null -w "%{http_code}" -X POST \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: invalid-$(date +%s%N)-2" \
  -d '{"customerId":"cus_456","items":[],"total":{"amount":250000,"currency":"VND"}}' \
  "$ORDERING_URL/orders")
assert_status "empty items" "400" "$CODE"

info "POST /orders — missing total"
CODE=$(curl_net -s -o /dev/null -w "%{http_code}" -X POST \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: invalid-$(date +%s%N)-3" \
  -d '{"customerId":"cus_456","items":[{"sku":"sku_iphone_15","quantity":1,"unitPrice":{"amount":250000,"currency":"VND"}}]}' \
  "$ORDERING_URL/orders")
assert_status "missing total" "400" "$CODE"

info "POST /orders — malformed JSON"
CODE=$(curl_net -s -o /dev/null -w "%{http_code}" -X POST \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: invalid-$(date +%s%N)-4" \
  -d 'not-json' \
  "$ORDERING_URL/orders")
assert_status "malformed JSON" "400" "$CODE"

# ── GET /orders — unknown orderId ─────────────────────────────────────────
echo ""
info "GET /orders — unknown orderId"
CODE=$(curl_net -s -o /dev/null -w "%{http_code}" \
  "$ORDERING_URL/orders/ord_doesnotexist")
assert_status "unknown orderId" "404" "$CODE"

# ── GET /orders/saga-state — unknown orderId ──────────────────────────────
echo ""
info "GET /orders/saga-state — unknown orderId"
CODE=$(curl_net -s -o /dev/null -w "%{http_code}" \
  "$ORDERING_URL/orders/ord_doesnotexist/saga-state")
assert_status "unknown orderId saga-state" "404" "$CODE"

# ── Summary ───────────────────────────────────────────────────────────────
echo ""
echo "========================================"
pass "Invalid request tests PASSED"
echo "========================================"
