package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	kafka "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.24.0"
	oteltrace "go.opentelemetry.io/otel/trace"
)

// ── OTel setup ─────────────────────────────────────────────────────────────

var tracer = otel.Tracer("ordering")

func initTracer() func() {
	endpoint := os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")
	if endpoint == "" {
		endpoint = "http://otel-collector:4318"
	}
	// otlptracehttp expects host:port without scheme
	host := strings.TrimPrefix(strings.TrimPrefix(endpoint, "https://"), "http://")

	ctx := context.Background()
	exp, err := otlptracehttp.New(ctx,
		otlptracehttp.WithEndpoint(host),
		otlptracehttp.WithInsecure(),
	)
	if err != nil {
		log.Printf("[otel] exporter init failed: %v — running without traces", err)
		return func() {}
	}

	res, _ := resource.New(ctx,
		resource.WithAttributes(semconv.ServiceName("ordering")),
	)

	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exp),
		sdktrace.WithResource(res),
	)
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	log.Printf("[otel] tracer initialized endpoint=%s", endpoint)
	return func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tp.Shutdown(ctx)
	}
}

// ── Service URLs (Docker Compose DNS) ─────────────────────────────────────

func inventoryURL() string {
	if u := os.Getenv("INVENTORY_URL"); u != "" {
		return u
	}
	return "http://inventory:5000"
}
func paymentURL() string {
	if u := os.Getenv("PAYMENT_URL"); u != "" {
		return u
	}
	return "http://payment:5000"
}
func billingURL() string {
	if u := os.Getenv("BILLING_URL"); u != "" {
		return u
	}
	return "http://billing:5000"
}
func customerURL() string {
	if u := os.Getenv("CUSTOMER_URL"); u != "" {
		return u
	}
	return "http://customer:5000"
}

// ── HTTP client (OTel transport injects W3C traceparent on every call) ─────

var httpClient = &http.Client{
	Timeout:   10 * time.Second,
	Transport: otelhttp.NewTransport(http.DefaultTransport),
}

func doJSON(ctx context.Context, method, url string, idempotencyKey string, body any, out any) (int, error) {
	var reqBody io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, fmt.Errorf("marshal: %w", err)
		}
		reqBody = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, url, reqBody)
	if err != nil {
		return 0, fmt.Errorf("new request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("http do: %w", err)
	}
	defer resp.Body.Close()

	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return resp.StatusCode, fmt.Errorf("decode response: %w", err)
		}
	}
	return resp.StatusCode, nil
}

// ── Domain types ───────────────────────────────────────────────────────────

type Money struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

type OrderItem struct {
	SKU       string `json:"sku"`
	Quantity  int    `json:"quantity"`
	UnitPrice Money  `json:"unitPrice"`
}

type OrderStatus string

const (
	StatusPending   OrderStatus = "Pending"
	StatusPaid      OrderStatus = "Paid"
	StatusCancelled OrderStatus = "Cancelled"
)

type SagaStep string

const (
	StepStarted             SagaStep = "STARTED"
	StepValidatingCustomer  SagaStep = "VALIDATING_CUSTOMER"
	StepReservingStock      SagaStep = "RESERVING_STOCK"
	StepProcessingPayment   SagaStep = "PROCESSING_PAYMENT"
	StepIssuingInvoice      SagaStep = "ISSUING_INVOICE"
	StepCommittingStock     SagaStep = "COMMITTING_STOCK"
	StepCompleted           SagaStep = "COMPLETED"
	StepReleasingStock      SagaStep = "RELEASING_STOCK"
	StepCompensatingPayment SagaStep = "COMPENSATING_PAYMENT"
	StepCancelled           SagaStep = "CANCELLED"
	StepCompensationFailed  SagaStep = "COMPENSATION_FAILED"
)

type SagaStatus string

const (
	SagaInProgress         SagaStatus = "IN_PROGRESS"
	SagaCompleted          SagaStatus = "COMPLETED"
	SagaCancelled          SagaStatus = "CANCELLED"
	SagaCompensationFailed SagaStatus = "COMPENSATION_FAILED"
)

// ── Storage ────────────────────────────────────────────────────────────────

type Order struct {
	OrderID    string      `json:"orderId"`
	CustomerID string      `json:"customerId"`
	Status     OrderStatus `json:"status"`
	Total      Money       `json:"total"`
	Items      []OrderItem `json:"items"`
	InvoiceID  *string     `json:"invoiceId"`
}

type SagaState struct {
	SagaID        string     `json:"sagaId"`
	OrderID       string     `json:"orderId"`
	CurrentStep   SagaStep   `json:"currentStep"`
	Status        SagaStatus `json:"status"`
	ReservationID string     `json:"-"`
	PaymentID     string     `json:"-"`
	// FailureCode is the HTTP status the handler should return to the client.
	// 0 means success (201 Created); 402 = payment declined; 409 = stock conflict.
	FailureCode int `json:"-"`
	// FailureReason is propagated into the OrderCancelled Kafka event.
	FailureReason string `json:"-"`
}

var (
	mu              sync.RWMutex
	orders          = map[string]*Order{}
	sagas           = map[string]*SagaState{}
	idempotencyKeys = map[string]string{}
)

// ── PostgreSQL ─────────────────────────────────────────────────────────────

var db *pgxpool.Pool

func initDB() {
	host := os.Getenv("ORDERING_DB_HOST")
	if host == "" {
		host = "ordering-db"
	}
	dbName := os.Getenv("ORDERING_DB_NAME")
	if dbName == "" {
		dbName = "ordering_db"
	}
	user := os.Getenv("ORDERING_DB_USER")
	if user == "" {
		user = "admin"
	}
	password := os.Getenv("ORDERING_DB_PASSWORD")
	if password == "" {
		password = "admin"
	}

	dsn := fmt.Sprintf("postgres://%s:%s@%s:5432/%s", user, password, host, dbName)

	var pool *pgxpool.Pool
	var err error
	for i := 1; i <= 30; i++ {
		pool, err = pgxpool.New(context.Background(), dsn)
		if err == nil {
			if pingErr := pool.Ping(context.Background()); pingErr == nil {
				break
			} else {
				pool.Close()
				pool = nil
				err = pingErr
			}
		}
		log.Printf("[db] attempt %d/30 connect failed: %v — retrying in 2s", i, err)
		time.Sleep(2 * time.Second)
	}
	if pool == nil {
		log.Printf("[db] WARNING: could not connect to PostgreSQL after 30 attempts: %v — running without DB persistence", err)
		return
	}

	db = pool
	log.Printf("[db] connected host=%s dbname=%s", host, dbName)

	ctx := context.Background()
	_, err = db.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS orders (
			order_id    TEXT PRIMARY KEY,
			customer_id TEXT NOT NULL,
			status      TEXT NOT NULL,
			total_amount BIGINT NOT NULL,
			currency    TEXT NOT NULL,
			invoice_id  TEXT,
			items_json  TEXT NOT NULL
		);
		CREATE TABLE IF NOT EXISTS sagas (
			order_id        TEXT PRIMARY KEY,
			saga_id         TEXT NOT NULL,
			current_step    TEXT NOT NULL,
			status          TEXT NOT NULL,
			reservation_id  TEXT NOT NULL DEFAULT '',
			payment_id      TEXT NOT NULL DEFAULT '',
			failure_code    INT  NOT NULL DEFAULT 0,
			failure_reason  TEXT NOT NULL DEFAULT ''
		);
		CREATE TABLE IF NOT EXISTS idempotency_keys (
			key      TEXT PRIMARY KEY,
			order_id TEXT NOT NULL
		);
	`)
	if err != nil {
		log.Printf("[db] WARNING: schema init failed: %v — running without DB persistence", err)
		db = nil
	} else {
		log.Printf("[db] schema ready")
	}
}

// saveOrderToDB persists an order to the database (upsert).
func saveOrderToDB(order *Order) error {
	if db == nil {
		return nil
	}
	itemsJSON, err := json.Marshal(order.Items)
	if err != nil {
		return fmt.Errorf("marshal items: %w", err)
	}
	_, err = db.Exec(context.Background(), `
		INSERT INTO orders (order_id, customer_id, status, total_amount, currency, invoice_id, items_json)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (order_id) DO UPDATE SET
			status       = EXCLUDED.status,
			invoice_id   = EXCLUDED.invoice_id,
			total_amount = EXCLUDED.total_amount,
			currency     = EXCLUDED.currency,
			items_json   = EXCLUDED.items_json
	`, order.OrderID, order.CustomerID, string(order.Status),
		order.Total.Amount, order.Total.Currency, order.InvoiceID, string(itemsJSON))
	return err
}

// saveSagaToDB persists a saga state to the database (upsert).
func saveSagaToDB(saga *SagaState) error {
	if db == nil {
		return nil
	}
	_, err := db.Exec(context.Background(), `
		INSERT INTO sagas (order_id, saga_id, current_step, status, reservation_id, payment_id, failure_code, failure_reason)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (order_id) DO UPDATE SET
			current_step   = EXCLUDED.current_step,
			status         = EXCLUDED.status,
			reservation_id = EXCLUDED.reservation_id,
			payment_id     = EXCLUDED.payment_id,
			failure_code   = EXCLUDED.failure_code,
			failure_reason = EXCLUDED.failure_reason
	`, saga.OrderID, saga.SagaID, string(saga.CurrentStep), string(saga.Status),
		saga.ReservationID, saga.PaymentID, saga.FailureCode, saga.FailureReason)
	return err
}

// getOrderFromDB fetches an order from the database.
func getOrderFromDB(orderID string) (*Order, error) {
	if db == nil {
		return nil, nil
	}
	row := db.QueryRow(context.Background(), `
		SELECT order_id, customer_id, status, total_amount, currency, invoice_id, items_json
		FROM orders WHERE order_id = $1
	`, orderID)

	var o Order
	var itemsJSON string
	var invoiceID *string
	err := row.Scan(&o.OrderID, &o.CustomerID, &o.Status, &o.Total.Amount, &o.Total.Currency, &invoiceID, &itemsJSON)
	if err != nil {
		return nil, err
	}
	o.InvoiceID = invoiceID
	if err := json.Unmarshal([]byte(itemsJSON), &o.Items); err != nil {
		return nil, fmt.Errorf("unmarshal items: %w", err)
	}
	return &o, nil
}

// getSagaFromDB fetches a saga state from the database.
func getSagaFromDB(orderID string) (*SagaState, error) {
	if db == nil {
		return nil, nil
	}
	row := db.QueryRow(context.Background(), `
		SELECT order_id, saga_id, current_step, status, reservation_id, payment_id, failure_code, failure_reason
		FROM sagas WHERE order_id = $1
	`, orderID)

	var s SagaState
	err := row.Scan(&s.OrderID, &s.SagaID, &s.CurrentStep, &s.Status,
		&s.ReservationID, &s.PaymentID, &s.FailureCode, &s.FailureReason)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// getIdempotencyKeyFromDB looks up an idempotency key in the database.
func getIdempotencyKeyFromDB(key string) (string, error) {
	if db == nil {
		return "", nil
	}
	row := db.QueryRow(context.Background(), `
		SELECT order_id FROM idempotency_keys WHERE key = $1
	`, key)
	var orderID string
	err := row.Scan(&orderID)
	if err != nil {
		return "", err
	}
	return orderID, nil
}

// saveIdempotencyKeyToDB persists an idempotency key mapping to the database.
func saveIdempotencyKeyToDB(key, orderID string) error {
	if db == nil {
		return nil
	}
	_, err := db.Exec(context.Background(), `
		INSERT INTO idempotency_keys (key, order_id) VALUES ($1, $2)
		ON CONFLICT (key) DO NOTHING
	`, key, orderID)
	return err
}

// ── Kafka ──────────────────────────────────────────────────────────────────

var kafkaWriter *kafka.Writer

type KafkaEvent struct {
	EventID     string    `json:"eventId"`
	EventType   string    `json:"eventType"`
	OccurredAt  time.Time `json:"occurredAt"`
	OrderID     string    `json:"orderId"`
	CustomerID  string    `json:"customerId"`
	TotalAmount int64     `json:"totalAmount"`
	Currency    string    `json:"currency"`
	InvoiceID   string    `json:"invoiceId,omitempty"`
	Reason      string    `json:"reason,omitempty"`
}

func initKafka() {
	broker := os.Getenv("KAFKA_BOOTSTRAP_SERVERS")
	if broker == "" {
		broker = "kafka:9092"
	}
	topic := os.Getenv("KAFKA_TOPIC")
	if topic == "" {
		topic = "ordering.events"
	}
	kafkaWriter = kafka.NewWriter(kafka.WriterConfig{
		Brokers:      []string{broker},
		Topic:        topic,
		Balancer:     &kafka.LeastBytes{},
		MaxAttempts:  3,
		RequiredAcks: int(kafka.RequireAll),
	})
	log.Printf("[kafka] writer ready topic=%s broker=%s", topic, broker)
}

func publishEvent(orderID, eventType, customerID string, totalAmount int64, currency, invoiceID, reason string) {
	if kafkaWriter == nil {
		return
	}
	evt := KafkaEvent{
		EventID:     uuid.New().String(),
		EventType:   eventType,
		OccurredAt:  time.Now().UTC(),
		OrderID:     orderID,
		CustomerID:  customerID,
		TotalAmount: totalAmount,
		Currency:    currency,
		InvoiceID:   invoiceID,
		Reason:      reason,
	}
	b, _ := json.Marshal(evt)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := kafkaWriter.WriteMessages(ctx, kafka.Message{Key: []byte(orderID), Value: b}); err != nil {
		log.Printf("[kafka] WARN publish failed event=%s order=%s err=%v", eventType, orderID, err)
	} else {
		log.Printf("[kafka] published event=%s order=%s", eventType, orderID)
	}
}

// ── Upstream call types ──────────────────────────────────────────────────

type customerResp struct {
	CustomerID string `json:"customerId"`
	FullName   string `json:"fullName"`
	Email      string `json:"email"`
}

type reservationItem struct {
	SKU      string `json:"sku"`
	Quantity int    `json:"quantity"`
}
type createReservationReq struct {
	OrderID string            `json:"orderId"`
	Items   []reservationItem `json:"items"`
}
type reservationResp struct {
	ReservationID string `json:"reservationId"`
	OrderID       string `json:"orderId"`
	Status        string `json:"status"`
}

type createPaymentReq struct {
	OrderID    string `json:"orderId"`
	CustomerID string `json:"customerId"`
	Amount     Money  `json:"amount"`
}
type paymentResp struct {
	PaymentID string `json:"paymentId"`
	OrderID   string `json:"orderId"`
	Status    string `json:"status"`
}

type refundPaymentReq struct {
	OrderID string `json:"orderId"`
	Amount  Money  `json:"amount"`
	Reason  string `json:"reason"`
}

type createInvoiceReq struct {
	OrderID    string `json:"orderId"`
	CustomerID string `json:"customerId"`
	Total      Money  `json:"total"`
}
type invoiceResp struct {
	InvoiceID  string `json:"invoiceId"`
	OrderID    string `json:"orderId"`
	CustomerID string `json:"customerId"`
	Total      Money  `json:"total"`
}

// ── Saga orchestration ─────────────────────────────────────────────────────

func setSagaStep(saga *SagaState, step SagaStep) {
	mu.Lock()
	saga.CurrentStep = step
	mu.Unlock()
	log.Printf("[saga %s] order=%s step=%s", saga.SagaID, saga.OrderID, step)
}

func runCheckoutSaga(ctx context.Context, order *Order, saga *SagaState, baseIdempotencyKey string) {
	ctx, span := tracer.Start(ctx, "saga.checkout",
		oteltrace.WithAttributes(
			attribute.String("saga.id", saga.SagaID),
			attribute.String("order.id", order.OrderID),
			attribute.String("customer.id", order.CustomerID),
			attribute.Int64("order.total", order.Total.Amount),
			attribute.String("order.currency", order.Total.Currency),
		),
	)
	defer span.End()

	log.Printf("[saga %s] START order=%s customer=%s total=%d %s items=%d",
		saga.SagaID, order.OrderID, order.CustomerID,
		order.Total.Amount, order.Total.Currency, len(order.Items))

	// ── Step 0: Validate customer ──────────────────────────────────────────
	setSagaStep(saga, StepValidatingCustomer)
	_, stepSpan := tracer.Start(ctx, "saga.validate-customer")

	var custResp customerResp
	status, err := doJSON(ctx, "GET",
		customerURL()+"/customers/"+order.CustomerID,
		"", nil, &custResp,
	)
	stepSpan.SetAttributes(attribute.Int("http.status_code", status))
	stepSpan.End()

	if err != nil || status == http.StatusNotFound {
		errMsg := fmt.Sprintf("customer not found customerId=%s status=%d err=%v", order.CustomerID, status, err)
		span.RecordError(fmt.Errorf("%s", errMsg))
		log.Printf("[saga %s] ERROR %s", saga.SagaID, errMsg)
		mu.Lock()
		saga.FailureCode = http.StatusUnprocessableEntity
		saga.FailureReason = "CustomerNotFound"
		mu.Unlock()
		compensate(ctx, order, saga, "CustomerNotFound")
		return
	}
	log.Printf("[saga %s] customer validated customerId=%s name=%s", saga.SagaID, order.CustomerID, custResp.FullName)

	// ── Step 1: Reserve stock ──────────────────────────────────────────────
	setSagaStep(saga, StepReservingStock)
	_, stepSpan = tracer.Start(ctx, "saga.reserve-stock")

	reservItems := make([]reservationItem, len(order.Items))
	for i, it := range order.Items {
		reservItems[i] = reservationItem{SKU: it.SKU, Quantity: it.Quantity}
	}
	var reservResp reservationResp
	status, err = doJSON(ctx, "POST",
		inventoryURL()+"/reservations",
		baseIdempotencyKey+"-reserve",
		createReservationReq{OrderID: order.OrderID, Items: reservItems},
		&reservResp,
	)
	stepSpan.SetAttributes(attribute.Int("http.status_code", status))
	stepSpan.End()

	if err != nil || status != http.StatusCreated {
		errMsg := fmt.Sprintf("inventory reserve failed status=%d err=%v", status, err)
		span.RecordError(fmt.Errorf("%s", errMsg))
		log.Printf("[saga %s] ERROR %s", saga.SagaID, errMsg)
		mu.Lock()
		if status == http.StatusConflict {
			saga.FailureCode = http.StatusConflict
			saga.FailureReason = "InsufficientStock"
		} else {
			saga.FailureReason = "InventoryError"
		}
		mu.Unlock()
		compensate(ctx, order, saga, saga.FailureReason)
		return
	}
	saga.ReservationID = reservResp.ReservationID
	log.Printf("[saga %s] stock reserved reservationId=%s", saga.SagaID, saga.ReservationID)

	// ── Step 2: Process payment ────────────────────────────────────────────
	setSagaStep(saga, StepProcessingPayment)
	_, stepSpan = tracer.Start(ctx, "saga.process-payment")

	var payResp paymentResp
	status, err = doJSON(ctx, "POST",
		paymentURL()+"/payments",
		baseIdempotencyKey+"-payment",
		createPaymentReq{
			OrderID:    order.OrderID,
			CustomerID: order.CustomerID,
			Amount:     order.Total,
		},
		&payResp,
	)
	stepSpan.SetAttributes(attribute.Int("http.status_code", status))
	stepSpan.End()

	// Accept 201 (new payment) or 200 (idempotent replay) as success; 409 = conflict (already exists)
	paymentOK := err == nil && (status == http.StatusCreated || status == http.StatusOK || status == http.StatusConflict)
	if !paymentOK {
		errMsg := fmt.Sprintf("payment failed status=%d err=%v", status, err)
		span.RecordError(fmt.Errorf("%s", errMsg))
		log.Printf("[saga %s] ERROR %s", saga.SagaID, errMsg)
		mu.Lock()
		if status == http.StatusPaymentRequired {
			saga.FailureCode = http.StatusPaymentRequired
			saga.FailureReason = "PaymentDeclined"
		} else {
			saga.FailureReason = "PaymentError"
		}
		mu.Unlock()
		compensate(ctx, order, saga, saga.FailureReason)
		return
	}
	saga.PaymentID = payResp.PaymentID
	log.Printf("[saga %s] payment captured paymentId=%s status=%s", saga.SagaID, saga.PaymentID, payResp.Status)

	// ── Step 3: Issue invoice ──────────────────────────────────────────────
	setSagaStep(saga, StepIssuingInvoice)
	_, stepSpan = tracer.Start(ctx, "saga.issue-invoice")

	var invResp invoiceResp
	status, err = doJSON(ctx, "POST",
		billingURL()+"/invoices",
		baseIdempotencyKey+"-invoice",
		createInvoiceReq{
			OrderID:    order.OrderID,
			CustomerID: order.CustomerID,
			Total:      order.Total,
		},
		&invResp,
	)
	stepSpan.SetAttributes(attribute.Int("http.status_code", status))
	stepSpan.End()

	if err != nil || status != http.StatusCreated {
		errMsg := fmt.Sprintf("billing invoice failed status=%d err=%v", status, err)
		span.RecordError(fmt.Errorf("%s", errMsg))
		log.Printf("[saga %s] ERROR %s — will refund payment and release stock", saga.SagaID, errMsg)
		mu.Lock()
		saga.FailureReason = "BillingFailed"
		mu.Unlock()
		compensate(ctx, order, saga, "BillingFailed")
		return
	}
	mu.Lock()
	order.InvoiceID = &invResp.InvoiceID
	mu.Unlock()
	log.Printf("[saga %s] invoice issued invoiceId=%s", saga.SagaID, invResp.InvoiceID)

	// Persist invoice ID update to DB
	if err := saveOrderToDB(order); err != nil {
		log.Printf("[db] WARN failed to update invoice_id for order=%s: %v", order.OrderID, err)
	}

	// ── Step 4: Commit stock ───────────────────────────────────────────────
	setSagaStep(saga, StepCommittingStock)
	_, stepSpan = tracer.Start(ctx, "saga.commit-stock")

	status, err = doJSON(ctx, "POST",
		inventoryURL()+"/reservations/"+saga.ReservationID+"/commit",
		baseIdempotencyKey+"-commit",
		nil,
		nil,
	)
	stepSpan.SetAttributes(attribute.Int("http.status_code", status))
	stepSpan.End()

	if err != nil || status != http.StatusOK {
		errMsg := fmt.Sprintf("inventory commit failed status=%d err=%v", status, err)
		span.RecordError(fmt.Errorf("%s", errMsg))
		log.Printf("[saga %s] ERROR %s — will refund payment and release stock", saga.SagaID, errMsg)
		mu.Lock()
		saga.FailureReason = "CommitFailed"
		mu.Unlock()
		compensate(ctx, order, saga, "CommitFailed")
		return
	}
	log.Printf("[saga %s] stock committed reservationId=%s", saga.SagaID, saga.ReservationID)

	// ── All steps done ─────────────────────────────────────────────────────
	mu.Lock()
	saga.CurrentStep = StepCompleted
	saga.Status = SagaCompleted
	order.Status = StatusPaid
	mu.Unlock()

	// Persist final completed state to DB
	if err := saveOrderToDB(order); err != nil {
		log.Printf("[db] WARN failed to persist completed order=%s: %v", order.OrderID, err)
	}
	if err := saveSagaToDB(saga); err != nil {
		log.Printf("[db] WARN failed to persist completed saga order=%s: %v", order.OrderID, err)
	}

	span.SetAttributes(attribute.String("saga.status", "COMPLETED"))
	log.Printf("[saga %s] COMPLETED order=%s invoiceId=%s", saga.SagaID, order.OrderID, invResp.InvoiceID)
	go publishEvent(order.OrderID, "OrderConfirmed", order.CustomerID,
		order.Total.Amount, order.Total.Currency, invResp.InvoiceID, "")
}

func compensate(ctx context.Context, order *Order, saga *SagaState, reason string) {
	ctx, span := tracer.Start(ctx, "saga.compensate",
		oteltrace.WithAttributes(
			attribute.String("saga.id", saga.SagaID),
			attribute.String("order.id", order.OrderID),
			attribute.String("reason", reason),
		),
	)
	defer span.End()

	log.Printf("[saga %s] COMPENSATION START order=%s reason=%s reservationId=%s paymentId=%s",
		saga.SagaID, order.OrderID, reason, saga.ReservationID, saga.PaymentID)

	compensationFailed := false

	if saga.PaymentID != "" {
		setSagaStep(saga, StepCompensatingPayment)
		_, stepSpan := tracer.Start(ctx, "saga.compensate-payment")

		status, err := doJSON(ctx, "POST",
			paymentURL()+"/payments/"+saga.PaymentID+"/refund",
			saga.SagaID+"-refund",
			refundPaymentReq{
				OrderID: order.OrderID,
				Amount:  order.Total,
				Reason:  "SagaCompensation: " + reason,
			},
			nil,
		)
		stepSpan.SetAttributes(attribute.Int("http.status_code", status))
		stepSpan.End()

		if err != nil || status != http.StatusOK {
			log.Printf("[saga %s] COMPENSATION ERROR refund failed status=%d err=%v — MANUAL INTERVENTION REQUIRED",
				saga.SagaID, status, err)
			compensationFailed = true
		} else {
			log.Printf("[saga %s] payment refunded paymentId=%s", saga.SagaID, saga.PaymentID)
		}
	}

	if saga.ReservationID != "" {
		setSagaStep(saga, StepReleasingStock)
		_, stepSpan := tracer.Start(ctx, "saga.release-stock")

		status, err := doJSON(ctx, "POST",
			inventoryURL()+"/reservations/"+saga.ReservationID+"/release",
			saga.SagaID+"-release",
			nil,
			nil,
		)
		stepSpan.SetAttributes(attribute.Int("http.status_code", status))
		stepSpan.End()

		if err != nil || status != http.StatusOK {
			log.Printf("[saga %s] COMPENSATION ERROR release stock failed status=%d err=%v — MANUAL INTERVENTION REQUIRED",
				saga.SagaID, status, err)
			compensationFailed = true
		} else {
			log.Printf("[saga %s] stock released reservationId=%s", saga.SagaID, saga.ReservationID)
		}
	}

	mu.Lock()
	if compensationFailed {
		saga.CurrentStep = StepCompensationFailed
		saga.Status = SagaCompensationFailed
		order.Status = StatusCancelled
		log.Printf("[saga %s] COMPENSATION_FAILED order=%s — requires manual intervention", saga.SagaID, order.OrderID)
	} else {
		saga.CurrentStep = StepCancelled
		saga.Status = SagaCancelled
		order.Status = StatusCancelled
		log.Printf("[saga %s] COMPENSATION DONE order=%s cancelled cleanly", saga.SagaID, order.OrderID)
	}
	mu.Unlock()

	span.SetAttributes(attribute.Bool("compensation.failed", compensationFailed))

	// Persist compensated state to DB
	if err := saveOrderToDB(order); err != nil {
		log.Printf("[db] WARN failed to persist cancelled order=%s: %v", order.OrderID, err)
	}
	if err := saveSagaToDB(saga); err != nil {
		log.Printf("[db] WARN failed to persist cancelled saga order=%s: %v", order.OrderID, err)
	}

	// Architecture rule: do NOT publish OrderCancelled if compensation itself failed
	// (customer must not receive a cancellation email while still being charged).
	if !compensationFailed {
		go publishEvent(order.OrderID, "OrderCancelled", order.CustomerID,
			order.Total.Amount, order.Total.Currency, "", reason)
	}
}

// ── Request / response types ───────────────────────────────────────────────

type CreateOrderRequest struct {
	CustomerID string      `json:"customerId"`
	Items      []OrderItem `json:"items"`
	Total      Money       `json:"total"`
}

type OrderResponse struct {
	OrderID    string      `json:"orderId"`
	CustomerID string      `json:"customerId"`
	Status     OrderStatus `json:"status"`
	Total      Money       `json:"total"`
	InvoiceID  *string     `json:"invoiceId"`
}

type SagaStateResponse struct {
	SagaID      string     `json:"sagaId"`
	OrderID     string     `json:"orderId"`
	CurrentStep SagaStep   `json:"currentStep"`
	Status      SagaStatus `json:"status"`
}

type ErrorResponse struct {
	Message string `json:"message"`
}

// ── Helpers ────────────────────────────────────────────────────────────────

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func orderToResponse(o *Order) OrderResponse {
	return OrderResponse{
		OrderID:    o.OrderID,
		CustomerID: o.CustomerID,
		Status:     o.Status,
		Total:      o.Total,
		InvoiceID:  o.InvoiceID,
	}
}

// ── Handlers ───────────────────────────────────────────────────────────────

func handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func handleCreateOrder(w http.ResponseWriter, r *http.Request) {
	idempotencyKey := r.Header.Get("Idempotency-Key")
	if idempotencyKey == "" {
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Message: "Idempotency-Key header is required"})
		return
	}

	var req CreateOrderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Message: "Invalid request payload"})
		return
	}
	if req.CustomerID == "" || len(req.Items) == 0 || req.Total.Amount == 0 || req.Total.Currency == "" {
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Message: "customerId, items, and total are required"})
		return
	}

	// Check idempotency: DB first, then in-memory
	if existingID, err := getIdempotencyKeyFromDB(idempotencyKey); err == nil && existingID != "" {
		mu.RLock()
		existing, ok := orders[existingID]
		mu.RUnlock()
		if !ok {
			// Not in memory — try to load from DB
			dbOrder, dbErr := getOrderFromDB(existingID)
			if dbErr == nil && dbOrder != nil {
				existing = dbOrder
				ok = true
			}
		}
		if ok && existing != nil {
			log.Printf("[ordering] duplicate idempotency-key=%s existing order=%s (from DB)", idempotencyKey, existingID)
			writeJSON(w, http.StatusConflict, ErrorResponse{
				Message: fmt.Sprintf("Duplicate Idempotency-Key; order %s already exists", existing.OrderID),
			})
			return
		}
	}

	mu.Lock()
	if existingID, ok := idempotencyKeys[idempotencyKey]; ok {
		existing := orders[existingID]
		mu.Unlock()
		log.Printf("[ordering] duplicate idempotency-key=%s existing order=%s", idempotencyKey, existingID)
		writeJSON(w, http.StatusConflict, ErrorResponse{
			Message: fmt.Sprintf("Duplicate Idempotency-Key; order %s already exists", existing.OrderID),
		})
		return
	}

	order := &Order{
		OrderID:    fmt.Sprintf("ord_%s", uuid.New().String()[:8]),
		CustomerID: req.CustomerID,
		Status:     StatusPending,
		Total:      req.Total,
		Items:      req.Items,
	}
	saga := &SagaState{
		SagaID:      fmt.Sprintf("saga_%s", uuid.New().String()[:8]),
		OrderID:     order.OrderID,
		CurrentStep: StepStarted,
		Status:      SagaInProgress,
	}
	orders[order.OrderID] = order
	sagas[order.OrderID] = saga
	idempotencyKeys[idempotencyKey] = order.OrderID
	mu.Unlock()

	// Persist initial state to DB before starting saga
	if err := saveOrderToDB(order); err != nil {
		log.Printf("[db] WARN failed to persist new order=%s: %v", order.OrderID, err)
	}
	if err := saveSagaToDB(saga); err != nil {
		log.Printf("[db] WARN failed to persist new saga order=%s: %v", order.OrderID, err)
	}
	if err := saveIdempotencyKeyToDB(idempotencyKey, order.OrderID); err != nil {
		log.Printf("[db] WARN failed to persist idempotency key order=%s: %v", order.OrderID, err)
	}

	log.Printf("[ordering] POST /orders order=%s customer=%s total=%d %s",
		order.OrderID, order.CustomerID, order.Total.Amount, order.Total.Currency)

	runCheckoutSaga(r.Context(), order, saga, idempotencyKey)

	mu.RLock()
	finalOrder := orders[order.OrderID]
	finalSaga := sagas[order.OrderID]
	mu.RUnlock()

	log.Printf("[ordering] order=%s final status=%s sagaStatus=%s", order.OrderID, finalOrder.Status, finalSaga.Status)

	// Map saga failure codes to appropriate HTTP responses
	switch finalSaga.FailureCode {
	case http.StatusPaymentRequired: // 402 — payment declined
		writeJSON(w, http.StatusPaymentRequired, orderToResponse(finalOrder))
	case http.StatusConflict: // 409 — insufficient stock
		writeJSON(w, http.StatusConflict, orderToResponse(finalOrder))
	case http.StatusUnprocessableEntity: // 422 — customer not found
		writeJSON(w, http.StatusUnprocessableEntity, orderToResponse(finalOrder))
	default:
		if finalSaga.Status == SagaCompleted {
			writeJSON(w, http.StatusCreated, orderToResponse(finalOrder))
		} else {
			// Saga failed for an unspecified reason (service error, timeout, etc.)
			writeJSON(w, http.StatusInternalServerError, orderToResponse(finalOrder))
		}
	}
}

func handleGetOrder(w http.ResponseWriter, r *http.Request) {
	orderID := chi.URLParam(r, "orderId")
	mu.RLock()
	order, ok := orders[orderID]
	mu.RUnlock()
	if !ok {
		// Fall back to DB
		dbOrder, err := getOrderFromDB(orderID)
		if err != nil || dbOrder == nil {
			log.Printf("[ordering] GET /orders/%s not found", orderID)
			writeJSON(w, http.StatusNotFound, ErrorResponse{Message: "Order not found"})
			return
		}
		order = dbOrder
	}
	log.Printf("[ordering] GET /orders/%s status=%s", orderID, order.Status)
	writeJSON(w, http.StatusOK, orderToResponse(order))
}

func handleCancelOrder(w http.ResponseWriter, r *http.Request) {
	orderID := chi.URLParam(r, "orderId")
	idempotencyKey := r.Header.Get("Idempotency-Key")
	if idempotencyKey == "" {
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Message: "Idempotency-Key header is required"})
		return
	}

	mu.Lock()
	order, ok := orders[orderID]
	if !ok {
		mu.Unlock()
		log.Printf("[ordering] POST /orders/%s/cancel not found", orderID)
		writeJSON(w, http.StatusNotFound, ErrorResponse{Message: "Order not found"})
		return
	}
	if order.Status != StatusPending {
		mu.Unlock()
		log.Printf("[ordering] POST /orders/%s/cancel conflict status=%s", orderID, order.Status)
		writeJSON(w, http.StatusConflict, ErrorResponse{
			Message: fmt.Sprintf("Cannot cancel order in status %s", order.Status),
		})
		return
	}
	order.Status = StatusCancelled
	saga := sagas[orderID]
	if saga != nil {
		saga.CurrentStep = StepCancelled
		saga.Status = SagaCancelled
	}
	mu.Unlock()

	// Persist cancellation to DB
	if err := saveOrderToDB(order); err != nil {
		log.Printf("[db] WARN failed to persist manual cancel order=%s: %v", orderID, err)
	}
	if saga != nil {
		if err := saveSagaToDB(saga); err != nil {
			log.Printf("[db] WARN failed to persist manual cancel saga order=%s: %v", orderID, err)
		}
	}

	log.Printf("[ordering] POST /orders/%s/cancel cancelled", orderID)
	go publishEvent(orderID, "OrderCancelled", order.CustomerID,
		order.Total.Amount, order.Total.Currency, "", "ManualCancellation")
	writeJSON(w, http.StatusOK, orderToResponse(order))
}

func handleGetSagaState(w http.ResponseWriter, r *http.Request) {
	orderID := chi.URLParam(r, "orderId")
	mu.RLock()
	saga, ok := sagas[orderID]
	mu.RUnlock()
	if !ok {
		// Fall back to DB
		dbSaga, err := getSagaFromDB(orderID)
		if err != nil || dbSaga == nil {
			log.Printf("[ordering] GET /orders/%s/saga-state not found", orderID)
			writeJSON(w, http.StatusNotFound, ErrorResponse{Message: "Order not found"})
			return
		}
		saga = dbSaga
	}
	log.Printf("[ordering] GET /orders/%s/saga-state step=%s status=%s", orderID, saga.CurrentStep, saga.Status)
	writeJSON(w, http.StatusOK, SagaStateResponse{
		SagaID:      saga.SagaID,
		OrderID:     saga.OrderID,
		CurrentStep: saga.CurrentStep,
		Status:      saga.Status,
	})
}

// ── Main ───────────────────────────────────────────────────────────────────

func main() {
	shutdown := initTracer()
	defer shutdown()

	initDB()
	initKafka()

	r := chi.NewRouter()
	r.Get("/health", handleHealth)
	r.Post("/orders", handleCreateOrder)
	r.Get("/orders/{orderId}", handleGetOrder)
	r.Post("/orders/{orderId}/cancel", handleCancelOrder)
	r.Get("/orders/{orderId}/saga-state", handleGetSagaState)

	// Wrap with OTel HTTP handler — creates server spans for every request
	handler := otelhttp.NewHandler(r, "ordering-server")

	log.Println("[ordering] listening on :5000")
	if err := http.ListenAndServe(":5000", handler); err != nil {
		log.Fatal(err)
	}
}
