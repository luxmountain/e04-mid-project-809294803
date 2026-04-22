#!/usr/bin/env bash
# Test: Idempotency-Key deduplication on POST /orders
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
echo " Idempotency Tests"
echo "========================================"

PAYLOAD=$(cat <<EOF
{
  "customerId": "cus_456",
  "items": [
    { "sku": "sku_macbook_pro", "quantity": 1, "unitPrice": { "amount": 999000, "currency": "VND" } }
  ],
  "total": { "amount": 999000, "currency": "VND" }
}
EOF
)

# ── Test 1: Same key twice → second is 409 ────────────────────────────────
echo ""
info "Test 1: Duplicate Idempotency-Key on POST /orders — expect 409 on second call"

IDEM_KEY="idem-test-$(date +%s%N)"
info "Using Idempotency-Key: $IDEM_KEY"

# First call — should succeed
RESPONSE=$(curl_net -fsS -w "\n%{http_code}" -X POST \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: $IDEM_KEY" \
  -d "$PAYLOAD" \
  "$ORDERING_URL/orders") || fail "First POST /orders failed"

HTTP_CODE=$(echo "$RESPONSE" | tail -1)
BODY=$(echo "$RESPONSE" | head -1)
info "First call ($HTTP_CODE): $BODY"
[[ "$HTTP_CODE" == "201" ]] || fail "Expected 201 on first call, got $HTTP_CODE"

ORDER_ID=$(echo "$BODY" | grep -o '"orderId":"[^"]*"' | cut -d'"' -f4)
pass "First call created order: $ORDER_ID"

# Second call with same key — should be rejected
RESPONSE=$(curl_net -s -w "\n%{http_code}" -X POST \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: $IDEM_KEY" \
  -d "$PAYLOAD" \
  "$ORDERING_URL/orders")

HTTP_CODE=$(echo "$RESPONSE" | tail -1)
BODY=$(echo "$RESPONSE" | head -1)
info "Second call ($HTTP_CODE): $BODY"
[[ "$HTTP_CODE" == "409" ]] || fail "Expected 409 on duplicate key, got $HTTP_CODE"
[[ "$BODY" == *"$ORDER_ID"* ]] || fail "Response should reference original orderId"
pass "Duplicate key returns 409 with original orderId"

# ── Test 2: Different key → new order created ─────────────────────────────
echo ""
info "Test 2: Different Idempotency-Key — expect new order (201)"

NEW_KEY="idem-test-$(date +%s%N)-new"
RESPONSE=$(curl_net -fsS -w "\n%{http_code}" -X POST \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: $NEW_KEY" \
  -d "$PAYLOAD" \
  "$ORDERING_URL/orders") || fail "POST /orders with new key failed"

HTTP_CODE=$(echo "$RESPONSE" | tail -1)
BODY=$(echo "$RESPONSE" | head -1)
info "New key call ($HTTP_CODE): $BODY"
[[ "$HTTP_CODE" == "201" ]] || fail "Expected 201 with new key, got $HTTP_CODE"

NEW_ORDER_ID=$(echo "$BODY" | grep -o '"orderId":"[^"]*"' | cut -d'"' -f4)
[[ "$NEW_ORDER_ID" != "$ORDER_ID" ]] || fail "Expected a different orderId with a new key"
pass "New key creates a new order: $NEW_ORDER_ID"

# ── Test 3: Missing key → 400 ─────────────────────────────────────────────
echo ""
info "Test 3: Missing Idempotency-Key header — expect 400"

RESPONSE=$(curl_net -s -w "\n%{http_code}" -X POST \
  -H "Content-Type: application/json" \
  -d "$PAYLOAD" \
  "$ORDERING_URL/orders")

HTTP_CODE=$(echo "$RESPONSE" | tail -1)
BODY=$(echo "$RESPONSE" | head -1)
info "No-key call ($HTTP_CODE): $BODY"
[[ "$HTTP_CODE" == "400" ]] || fail "Expected 400, got $HTTP_CODE"
pass "Missing Idempotency-Key returns 400"

# ── Summary ───────────────────────────────────────────────────────────────
echo ""
echo "========================================"
pass "Idempotency tests PASSED"
echo "========================================"
