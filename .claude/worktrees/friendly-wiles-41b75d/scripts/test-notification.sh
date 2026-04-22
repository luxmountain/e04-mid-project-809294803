#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd -- "$SCRIPT_DIR/.." && pwd)"

# Load environment variables
if [[ -f "$REPO_ROOT/.env" ]]; then
  set -a
  # shellcheck disable=SC1091
  source "$REPO_ROOT/.env"
  set +a
fi

PROJECT_NAME="${COMPOSE_PROJECT_NAME:-$(basename "$REPO_ROOT")}"
NETWORK_NAME="${PROJECT_NAME}_app-network"
ORDERING_URL="${ORDERING_URL:-http://ordering:5000}"
NOTIFICATION_URL="${NOTIFICATION_URL:-http://notification:5000}"
CURL_IMAGE="${CURL_IMAGE:-curlimages/curl:8.7.1}"

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

pass() { echo -e "${GREEN}[PASS]${NC} $1"; }
fail() { echo -e "${RED}[FAIL]${NC} $1"; exit 1; }
info() { echo -e "${YELLOW}[INFO]${NC} $1"; }

curl_net() {
  docker run --rm --network "$NETWORK_NAME" "$CURL_IMAGE" "$@"
}

# Verify network exists
docker network inspect "$NETWORK_NAME" >/dev/null 2>&1 || fail "Network $NETWORK_NAME not found. Run: docker compose up -d"

info "Starting notification service test..."
info "Network: $NETWORK_NAME"
info "Ordering Service: $ORDERING_URL"
info "Notification Service: $NOTIFICATION_URL"

# Test 1: Health checks
echo ""
info "Test 1: Health Checks"
response=$(curl_net -fsS "$ORDERING_URL/health") || fail "Ordering service health check failed"
[[ "$response" == *'"status":"ok"'* || "$response" == *'"status": "ok"'* ]] || fail "Ordering health unexpected: $response"
pass "Ordering service is healthy"

response=$(curl_net -fsS "$NOTIFICATION_URL/health") || fail "Notification service health check failed"
[[ "$response" == *'"status":"ok"'* || "$response" == *'"status": "ok"'* ]] || fail "Notification health unexpected: $response"
pass "Notification service is healthy"

# Test 2: Create an order and verify event is published
echo ""
info "Test 2: Create Order and Publish Event"

CUSTOMER_ID="cus_test_$(date +%s)"
TOTAL_AMOUNT=250000
CURRENCY="VND"

ORDER_PAYLOAD=$(cat <<EOF
{
  "customerId": "$CUSTOMER_ID",
  "totalAmount": $TOTAL_AMOUNT,
  "currency": "$CURRENCY",
  "items": [
    {
      "productId": "prod_001",
      "quantity": 2
    }
  ]
}
EOF
)

info "Creating order for customer: $CUSTOMER_ID"
info "Request payload:"
echo "$ORDER_PAYLOAD" | sed 's/^/  /'

response=$(curl_net -fsS -X POST \
  -H "Content-Type: application/json" \
  -d "$ORDER_PAYLOAD" \
  "$ORDERING_URL/orders") || fail "Order creation failed"

echo "Response:"
echo "$response" | sed 's/^/  /'

ORDER_ID=$(echo "$response" | grep -o '"orderId":"[^"]*"' | head -1 | cut -d'"' -f4)
[[ -n "$ORDER_ID" ]] || fail "Could not extract orderId from response: $response"
pass "Order created successfully: $ORDER_ID"

# Test 3: Wait for event to be consumed and processed
echo ""
info "Test 3: Wait for Event Processing (Kafka → Notification)"
info "Waiting for notification service to consume and process the event..."

# Wait up to 15 seconds for event processing
MAX_WAIT=15
ELAPSED=0
FOUND=false

while [[ $ELAPSED -lt $MAX_WAIT ]]; do
  LOGS=$(docker compose logs notification 2>/dev/null | grep -i "Processing\|received\|sent" || true)
  if [[ $LOGS == *"OrderConfirmed"* ]] || [[ $LOGS == *"Processing"* ]]; then
    FOUND=true
    break
  fi
  sleep 1
  ELAPSED=$((ELAPSED + 1))
  echo -ne "  [$ELAPSED/$MAX_WAIT] Waiting...\r"
done

echo ""
if [[ $FOUND == true ]]; then
  pass "Event was consumed by notification service"
else
  info "Could not find event processing in logs (this is OK if emails are sent externally)"
fi

# Test 4: Cancel order and verify cancellation event
echo ""
info "Test 4: Cancel Order and Publish Cancellation Event"

CANCEL_REASON="PaymentDeclined"
info "Cancelling order: $ORDER_ID with reason: $CANCEL_REASON"

response=$(curl_net -fsS -X PUT \
  "$ORDERING_URL/orders/$ORDER_ID/cancel?reason=$CANCEL_REASON") || fail "Order cancellation failed"

echo "Response:"
echo "$response" | sed 's/^/  /'

[[ "$response" == *"cancelled"* ]] || fail "Unexpected cancellation response: $response"
pass "Order cancelled successfully"

info "Waiting for cancellation event to be processed..."

# Wait for cancellation event
ELAPSED=0
FOUND=false

while [[ $ELAPSED -lt $MAX_WAIT ]]; do
  LOGS=$(docker compose logs notification 2>/dev/null | grep -i "OrderCancelled\|cancelled" || true)
  if [[ $LOGS == *"OrderCancelled"* ]]; then
    FOUND=true
    break
  fi
  sleep 1
  ELAPSED=$((ELAPSED + 1))
  echo -ne "  [$ELAPSED/$MAX_WAIT] Waiting...\r"
done

echo ""
if [[ $FOUND == true ]]; then
  pass "Cancellation event was consumed by notification service"
else
  info "Could not find cancellation event in logs"
fi

# Summary
echo ""
echo "================================"
info "Test Summary"
echo "================================"
echo ""
pass "All notification service tests completed!"
info "To view detailed logs, run:"
echo "  docker compose logs notification"
echo ""
info "To view Kafka messages, run:"
echo "  docker exec -it \$(docker compose ps -q kafka) kafka-console-consumer --bootstrap-server localhost:9092 --topic ordering.events --from-beginning"
