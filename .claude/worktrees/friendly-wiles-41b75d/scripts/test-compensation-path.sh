#!/usr/bin/env bash
# Test: Force saga compensation and verify rollback evidence.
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
LOG_LOOKBACK="${LOG_LOOKBACK:-90s}"

GREEN='\033[0;32m'; RED='\033[0;31m'; YELLOW='\033[1;33m'; NC='\033[0m'
pass() { echo -e "${GREEN}[PASS]${NC} $1"; }
fail() { echo -e "${RED}[FAIL]${NC} $1"; exit 1; }
info() { echo -e "${YELLOW}[INFO]${NC} $1"; }

curl_net() { docker run --rm --network "$NETWORK_NAME" "$CURL_IMAGE" "$@"; }

docker network inspect "$NETWORK_NAME" >/dev/null 2>&1 \
  || fail "Network $NETWORK_NAME not found — run: docker compose up -d"

echo "========================================"
echo " Compensation Path Test"
echo "========================================"

# ── 1. Health checks ──────────────────────────────────────────────────────
info "Step 1: Health checks"
for svc in ordering inventory payment billing customer; do
  body=$(curl_net -fsS "http://${svc}:5000/health") \
    || fail "$svc health request failed"
  [[ "$body" == *'"status"'*'"ok"'* ]] || fail "$svc health unexpected body: $body"
  pass "$svc healthy"
done

# ── 2. Trigger insufficient stock failure ─────────────────────────────────
echo ""
info "Step 2: POST /orders with oversized quantity to force inventory conflict"

IDEM_KEY="test-comp-$(date +%s%N)"
PAYLOAD=$(cat <<EOF
{
  "customerId": "cus_456",
  "items": [
    { "sku": "sku_iphone_15", "quantity": 999999, "unitPrice": { "amount": 250000, "currency": "VND" } }
  ],
  "total": { "amount": 250000, "currency": "VND" }
}
EOF
)

RESPONSE=$(curl_net -s -w "\n%{http_code}" -X POST \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: $IDEM_KEY" \
  -d "$PAYLOAD" \
  "$ORDERING_URL/orders")

HTTP_CODE=$(echo "$RESPONSE" | tail -1)
BODY=$(echo "$RESPONSE" | head -1)

info "Response ($HTTP_CODE): $BODY"
[[ "$HTTP_CODE" == "409" ]] || fail "Expected 409 (insufficient stock), got $HTTP_CODE"

ORDER_ID=$(echo "$BODY" | grep -o '"orderId":"[^"]*"' | cut -d'"' -f4)
[[ -n "$ORDER_ID" ]] || fail "Could not extract orderId from response body"
pass "Order failed as expected: $ORDER_ID"

# ── 3. Verify order state is Cancelled ────────────────────────────────────
echo ""
info "Step 3: Verify order state"

RESPONSE=$(curl_net -fsS -w "\n%{http_code}" "$ORDERING_URL/orders/$ORDER_ID") \
  || fail "GET /orders/$ORDER_ID failed"
HTTP_CODE=$(echo "$RESPONSE" | tail -1)
BODY=$(echo "$RESPONSE" | head -1)

info "Order response ($HTTP_CODE): $BODY"
[[ "$HTTP_CODE" == "200" ]] || fail "Expected 200 for GET /orders/$ORDER_ID, got $HTTP_CODE"
[[ "$BODY" == *'"status":"Cancelled"'* ]] || fail "Expected order status Cancelled, got: $BODY"
pass "Order status is Cancelled"

# ── 4. Verify saga state is CANCELLED ─────────────────────────────────────
echo ""
info "Step 4: Verify saga state"

RESPONSE=$(curl_net -fsS -w "\n%{http_code}" "$ORDERING_URL/orders/$ORDER_ID/saga-state") \
  || fail "GET /orders/$ORDER_ID/saga-state failed"
HTTP_CODE=$(echo "$RESPONSE" | tail -1)
BODY=$(echo "$RESPONSE" | head -1)

info "Saga response ($HTTP_CODE): $BODY"
[[ "$HTTP_CODE" == "200" ]] || fail "Expected 200 for saga-state, got $HTTP_CODE"
[[ "$BODY" == *'"status":"CANCELLED"'* ]] || fail "Expected saga status CANCELLED, got: $BODY"
pass "Saga status is CANCELLED"

# ── 5. Strict evidence check in ordering logs ─────────────────────────────
echo ""
info "Step 5: Verify compensation evidence in ordering logs"

LOGS=$(docker compose logs ordering --since "$LOG_LOOKBACK" 2>/dev/null || true)

echo "$LOGS" | grep -q "COMPENSATION START order=$ORDER_ID" \
  || fail "Missing log evidence: COMPENSATION START for order $ORDER_ID"

echo "$LOGS" | grep -q "COMPENSATION DONE order=$ORDER_ID" \
  || fail "Missing log evidence: COMPENSATION DONE for order $ORDER_ID"

echo "$LOGS" | grep -q "InsufficientStock\|inventory reserve failed" \
  || fail "Missing failure reason evidence (InsufficientStock or inventory reserve failed)"

pass "Compensation logs verified"

# ── Summary ───────────────────────────────────────────────────────────────
echo ""
echo "========================================"
pass "Compensation path test PASSED"
info "orderId=$ORDER_ID"
echo "========================================"
