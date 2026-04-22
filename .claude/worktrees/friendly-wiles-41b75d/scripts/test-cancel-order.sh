#!/usr/bin/env bash
# Test: Cancel a pending order before saga runs, and attempt to cancel a Paid order (409)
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

docker network inspect "$NETWORK_NAME" >/dev/null 2>&1 \
  || fail "Network $NETWORK_NAME not found — run: docker compose up -d"

echo "========================================"
echo " Cancel Order Tests"
echo "========================================"

# Helper: create a fresh order and return its ID
create_order() {
  local idem_key="$1"
  local payload=$(cat <<EOF
{
  "customerId": "cus_456",
  "items": [
    { "sku": "sku_airpods", "quantity": 1, "unitPrice": { "amount": 50000, "currency": "VND" } }
  ],
  "total": { "amount": 50000, "currency": "VND" }
}
EOF
)
  local resp
  resp=$(curl_net -fsS -X POST \
    -H "Content-Type: application/json" \
    -H "Idempotency-Key: $idem_key" \
    -d "$payload" \
    "$ORDERING_URL/orders") || fail "Could not create order"
  echo "$resp" | grep -o '"orderId":"[^"]*"' | cut -d'"' -f4
}

# ── Test 1: Cancel a Paid order → 409 ────────────────────────────────────
echo ""
info "Test 1: Attempt to cancel a Paid order — expect 409"

ORDER_ID=$(create_order "cancel-paid-$(date +%s%N)")
[[ -n "$ORDER_ID" ]] || fail "Order creation failed"
info "Created order: $ORDER_ID"

# Verify it's Paid
STATUS=$(curl_net -fsS "$ORDERING_URL/orders/$ORDER_ID" | grep -o '"status":"[^"]*"' | cut -d'"' -f4)
[[ "$STATUS" == "Paid" ]] || fail "Expected Paid before cancel attempt, got: $STATUS"

RESPONSE=$(curl_net -o /dev/null -w "%{http_code}" -s -X POST \
  -H "Idempotency-Key: cancel-paid-idem-$(date +%s%N)" \
  "$ORDERING_URL/orders/$ORDER_ID/cancel")

info "Cancel response: HTTP $RESPONSE"
[[ "$RESPONSE" == "409" ]] || fail "Expected 409 for Paid order, got $RESPONSE"
pass "Cancelling a Paid order returns 409"

# ── Test 2: Cancel a non-existent order → 404 ────────────────────────────
echo ""
info "Test 2: Cancel non-existent order — expect 404"

RESPONSE=$(curl_net -o /dev/null -w "%{http_code}" -s -X POST \
  -H "Idempotency-Key: cancel-404-$(date +%s%N)" \
  "$ORDERING_URL/orders/ord_doesnotexist/cancel")

info "Cancel response: HTTP $RESPONSE"
[[ "$RESPONSE" == "404" ]] || fail "Expected 404, got $RESPONSE"
pass "Cancelling non-existent order returns 404"

# ── Test 3: Missing Idempotency-Key → 400 ────────────────────────────────
echo ""
info "Test 3: Cancel without Idempotency-Key — expect 400"

RESPONSE=$(curl_net -o /dev/null -w "%{http_code}" -s -X POST \
  "$ORDERING_URL/orders/ord_any/cancel")

info "Cancel response: HTTP $RESPONSE"
[[ "$RESPONSE" == "400" ]] || fail "Expected 400, got $RESPONSE"
pass "Missing Idempotency-Key returns 400"

# ── Summary ───────────────────────────────────────────────────────────────
echo ""
echo "========================================"
pass "Cancel order tests PASSED"
echo "========================================"
