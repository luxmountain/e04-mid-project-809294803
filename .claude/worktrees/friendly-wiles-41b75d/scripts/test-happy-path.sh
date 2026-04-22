#!/usr/bin/env bash
# Test: Successful checkout saga (reserve → payment → invoice → commit)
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
echo " Happy Path — Checkout Saga"
echo "========================================"

# ── 1. Health checks ──────────────────────────────────────────────────────
info "Step 1: Health checks"
for svc in ordering inventory billing payment customer; do
  body=$(curl_net -fsS "http://${svc}:5000/health") \
    || fail "$svc health request failed"
  [[ "$body" == *'"status"'*'"ok"'* ]] || fail "$svc health unexpected body: $body"
  pass "$svc healthy"
done

# ── 2. Create order ───────────────────────────────────────────────────────
echo ""
info "Step 2: POST /orders"

IDEM_KEY="test-happy-$(date +%s%N)"
PAYLOAD=$(cat <<EOF
{
  "customerId": "cus_456",
  "items": [
    { "sku": "sku_iphone_15", "quantity": 1, "unitPrice": { "amount": 250000, "currency": "VND" } }
  ],
  "total": { "amount": 250000, "currency": "VND" }
}
EOF
)

info "Idempotency-Key: $IDEM_KEY"
RESPONSE=$(curl_net -fsS -w "\n%{http_code}" -X POST \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: $IDEM_KEY" \
  -d "$PAYLOAD" \
  "$ORDERING_URL/orders") || fail "POST /orders failed"

HTTP_CODE=$(echo "$RESPONSE" | tail -1)
BODY=$(echo "$RESPONSE" | head -1)

info "Response ($HTTP_CODE): $BODY"
[[ "$HTTP_CODE" == "201" ]] || fail "Expected 201, got $HTTP_CODE"

ORDER_ID=$(echo "$BODY" | grep -o '"orderId":"[^"]*"' | cut -d'"' -f4)
[[ -n "$ORDER_ID" ]] || fail "Could not extract orderId"
pass "Order created: $ORDER_ID"

# ── 3. Verify order is Paid ───────────────────────────────────────────────
echo ""
info "Step 3: GET /orders/$ORDER_ID"

RESPONSE=$(curl_net -fsS -w "\n%{http_code}" "$ORDERING_URL/orders/$ORDER_ID") \
  || fail "GET /orders/$ORDER_ID failed"
HTTP_CODE=$(echo "$RESPONSE" | tail -1)
BODY=$(echo "$RESPONSE" | head -1)

info "Response ($HTTP_CODE): $BODY"
[[ "$HTTP_CODE" == "200" ]] || fail "Expected 200, got $HTTP_CODE"
[[ "$BODY" == *'"status"'*'"Paid"'* ]] || fail "Expected status=Paid, got: $BODY"
pass "Order status is Paid"

INVOICE_ID=$(echo "$BODY" | grep -o '"invoiceId":"[^"]*"' | cut -d'"' -f4)
[[ -n "$INVOICE_ID" ]] || fail "invoiceId is missing — billing step may have failed"
pass "Invoice issued: $INVOICE_ID"

# ── 4. Verify saga state is COMPLETED ─────────────────────────────────────
echo ""
info "Step 4: GET /orders/$ORDER_ID/saga-state"

RESPONSE=$(curl_net -fsS -w "\n%{http_code}" "$ORDERING_URL/orders/$ORDER_ID/saga-state") \
  || fail "GET saga-state failed"
HTTP_CODE=$(echo "$RESPONSE" | tail -1)
BODY=$(echo "$RESPONSE" | head -1)

info "Response ($HTTP_CODE): $BODY"
[[ "$HTTP_CODE" == "200" ]] || fail "Expected 200, got $HTTP_CODE"
[[ "$BODY" == *'"currentStep"'*'"COMPLETED"'* ]] || fail "Expected COMPLETED step, got: $BODY"
[[ "$BODY" == *'"status"'*'"COMPLETED"'* ]] || fail "Expected COMPLETED status, got: $BODY"
pass "Saga state is COMPLETED"

# ── Summary ───────────────────────────────────────────────────────────────
echo ""
echo "========================================"
pass "Happy path test PASSED"
info "orderId=$ORDER_ID invoiceId=$INVOICE_ID"
echo "========================================"
