import asyncio
import json
import logging
import os
import sqlite3
from contextlib import asynccontextmanager
from datetime import datetime
from typing import Any

import aiosqlite
import httpx
from aiokafka import AIOKafkaConsumer
from aiosmtplib import SMTP
from email.mime.text import MIMEText
from email.mime.multipart import MIMEMultipart
from fastapi import FastAPI

# Configure logging
logging.basicConfig(level=logging.INFO)
logger = logging.getLogger(__name__)

# Load environment variables
KAFKA_BOOTSTRAP_SERVERS = os.getenv("KAFKA_BOOTSTRAP_SERVERS", "kafka:9092")
KAFKA_TOPIC = os.getenv("KAFKA_TOPIC", "ordering.events")

SMTP_HOST = os.getenv("SMTP_HOST", "smtp-relay.brevo.com")
SMTP_PORT = int(os.getenv("SMTP_PORT", "587"))
SMTP_USER = os.getenv("SMTP_USERNAME", "")
SMTP_PASSWORD = os.getenv("SMTP_API_KEY", "")
SENDER_EMAIL = os.getenv("SMTP_FROM_ADDRESS", "noreply@example.com")

CUSTOMER_SERVICE_URL = os.getenv("CUSTOMER_SERVICE_URL", "http://customer:5000")
NOTIFICATION_TO_ADDRESS = os.getenv("NOTIFICATION_TO_ADDRESS", "").strip()

OTEL_EXPORTER_OTLP_ENDPOINT = os.getenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://otel-collector:4318")

# SQLite path for durable event deduplication (mounted volume: /data)
DEDUP_DB_PATH = os.getenv("DEDUP_DB_PATH", "/data/processed_events.db")


# ── Deduplication (SQLite) ─────────────────────────────────────────────────

async def init_dedup_db() -> None:
    """Create the dedup table if it does not exist."""
    async with aiosqlite.connect(DEDUP_DB_PATH) as db:
        await db.execute(
            "CREATE TABLE IF NOT EXISTS processed_events "
            "(event_id TEXT PRIMARY KEY, processed_at TEXT NOT NULL)"
        )
        await db.commit()
    logger.info("[dedup] SQLite database ready at %s", DEDUP_DB_PATH)


async def is_event_processed(event_id: str) -> bool:
    """Return True if the event_id has already been processed."""
    async with aiosqlite.connect(DEDUP_DB_PATH) as db:
        async with db.execute(
            "SELECT 1 FROM processed_events WHERE event_id = ?", (event_id,)
        ) as cursor:
            return await cursor.fetchone() is not None


async def mark_event_processed(event_id: str) -> None:
    """Persist event_id so future duplicates are ignored."""
    async with aiosqlite.connect(DEDUP_DB_PATH) as db:
        await db.execute(
            "INSERT OR IGNORE INTO processed_events (event_id, processed_at) VALUES (?, ?)",
            (event_id, datetime.utcnow().isoformat()),
        )
        await db.commit()


def setup_otel():
    """OpenTelemetry placeholder for future instrumentation."""
    logger.info("OpenTelemetry instrumentation is currently disabled")


async def fetch_customer_email(customer_id: str) -> str | None:
    """Fetch customer email from Customer service"""
    try:
        async with httpx.AsyncClient() as client:
            response = await client.get(
                f"{CUSTOMER_SERVICE_URL}/customers/{customer_id}",
                timeout=5.0
            )
            if response.status_code == 200:
                data = response.json()
                return data.get("email")
    except Exception as e:
        logger.error(f"Failed to fetch customer {customer_id}: {e}")
    return None


async def resolve_recipient_email(customer_id: str) -> str | None:
    """Resolve recipient with fallback to a fixed address for environments without customer data."""
    customer_email = await fetch_customer_email(customer_id)
    if customer_email:
        return customer_email

    if NOTIFICATION_TO_ADDRESS:
        logger.warning(
            "Customer email unavailable for customerId=%s, using NOTIFICATION_TO_ADDRESS fallback",
            customer_id,
        )
        return NOTIFICATION_TO_ADDRESS

    logger.warning(
        "Customer email unavailable for customerId=%s and NOTIFICATION_TO_ADDRESS is not configured",
        customer_id,
    )
    return None


async def send_email(recipient: str, subject: str, html_body: str) -> bool:
    """Send email via SMTP"""
    try:
        msg = MIMEMultipart("alternative")
        msg["Subject"] = subject
        msg["From"] = SENDER_EMAIL
        msg["To"] = recipient

        msg.attach(MIMEText(html_body, "html"))

        async with SMTP(hostname=SMTP_HOST, port=SMTP_PORT) as smtp:
            await smtp.login(SMTP_USER, SMTP_PASSWORD)
            await smtp.send_message(msg)
            logger.info(f"Email sent to {recipient}")
            return True
    except Exception as e:
        logger.error(f"Failed to send email to {recipient}: {e}")
        return False


def create_confirmation_email(order_id: str, customer_id: str, total_amount: int, currency: str) -> str:
    """Create order confirmation email HTML"""
    amount_display = f"{total_amount / 100:.2f}" if currency in ["USD", "EUR"] else str(total_amount)
    return f"""
    <html>
        <body style="font-family: Arial, sans-serif;">
            <div style="background-color: #f8f9fa; padding: 20px; border-radius: 8px;">
                <h2>Order Confirmation</h2>
                <p>Dear Customer,</p>
                <p>Your order has been successfully confirmed!</p>
                <div style="background-color: white; padding: 15px; border-radius: 5px; margin: 20px 0;">
                    <p><strong>Order ID:</strong> {order_id}</p>
                    <p><strong>Amount:</strong> {amount_display} {currency}</p>
                    <p><strong>Date:</strong> {datetime.now().strftime('%Y-%m-%d %H:%M:%S')}</p>
                </div>
                <p>Thank you for your purchase!</p>
                <p>Best regards,<br/>The Team</p>
            </div>
        </body>
    </html>
    """


def create_cancellation_email(order_id: str, reason: str, total_amount: int, currency: str) -> str:
    """Create order cancellation email HTML"""
    amount_display = f"{total_amount / 100:.2f}" if currency in ["USD", "EUR"] else str(total_amount)
    reason_display = {
        "PaymentDeclined": "Payment was declined",
        "InsufficientStock": "Insufficient stock",
        "BillingFailed": "Billing failed",
        "ManualCancellation": "Order was manually cancelled"
    }.get(reason, "Order was cancelled")

    return f"""
    <html>
        <body style="font-family: Arial, sans-serif;">
            <div style="background-color: #f8f9fa; padding: 20px; border-radius: 8px;">
                <h2>Order Cancellation</h2>
                <p>Dear Customer,</p>
                <p>Your order has been cancelled.</p>
                <div style="background-color: white; padding: 15px; border-radius: 5px; margin: 20px 0;">
                    <p><strong>Order ID:</strong> {order_id}</p>
                    <p><strong>Reason:</strong> {reason_display}</p>
                    <p><strong>Amount (refunded):</strong> {amount_display} {currency}</p>
                    <p><strong>Date:</strong> {datetime.now().strftime('%Y-%m-%d %H:%M:%S')}</p>
                </div>
                <p>If you have any questions, please contact support.</p>
                <p>Best regards,<br/>The Team</p>
            </div>
        </body>
    </html>
    """


async def handle_order_confirmed(event: dict[str, Any]) -> bool:
    """Handle OrderConfirmed event. Returns True if processing succeeded."""
    event_id = event.get("eventId")

    if await is_event_processed(event_id):
        logger.info(f"Event {event_id} already processed, skipping")
        return True

    order_id = event.get("orderId")
    customer_id = event.get("customerId")
    total_amount = event.get("totalAmount", 0)
    currency = event.get("currency", "")

    logger.info(f"Processing OrderConfirmed event: {order_id} for customer {customer_id}")

    recipient_email = await resolve_recipient_email(customer_id)
    if not recipient_email:
        logger.warning(f"Could not fetch email for customer {customer_id}")
        return False

    html_body = create_confirmation_email(order_id, customer_id, total_amount, currency)
    success = await send_email(recipient_email, f"Order Confirmation - {order_id}", html_body)

    if success:
        await mark_event_processed(event_id)
        logger.info(f"Successfully processed OrderConfirmed event {event_id}")

    return success


async def handle_order_cancelled(event: dict[str, Any]) -> bool:
    """Handle OrderCancelled event. Returns True if processing succeeded."""
    event_id = event.get("eventId")

    if await is_event_processed(event_id):
        logger.info(f"Event {event_id} already processed, skipping")
        return True

    order_id = event.get("orderId")
    customer_id = event.get("customerId")
    reason = event.get("reason", "")
    currency = event.get("currency", "")
    total_amount = event.get("totalAmount", 0)

    logger.info(f"Processing OrderCancelled event: {order_id} for customer {customer_id}, reason: {reason}")

    recipient_email = await resolve_recipient_email(customer_id)
    if not recipient_email:
        logger.warning(f"Could not fetch email for customer {customer_id}")
        return False

    html_body = create_cancellation_email(order_id, reason, total_amount, currency)
    success = await send_email(recipient_email, f"Order Cancelled - {order_id}", html_body)

    if success:
        await mark_event_processed(event_id)
        logger.info(f"Successfully processed OrderCancelled event {event_id}")

    return success


async def consume_events() -> None:
    """Consume events from Kafka topic with manual commit after successful processing."""
    consumer = None
    try:
        consumer = AIOKafkaConsumer(
            KAFKA_TOPIC,
            bootstrap_servers=KAFKA_BOOTSTRAP_SERVERS,
            group_id="notification-service",
            value_deserializer=lambda m: json.loads(m.decode("utf-8")),
            auto_offset_reset="earliest",
            enable_auto_commit=False,  # Manual commit after SMTP success
        )
        await consumer.start()
        logger.info(f"Started consuming from topic {KAFKA_TOPIC}")

        try:
            async for message in consumer:
                try:
                    event = message.value
                    event_type = event.get("eventType")
                    success = False

                    if event_type == "OrderConfirmed":
                        success = await handle_order_confirmed(event)
                    elif event_type == "OrderCancelled":
                        success = await handle_order_cancelled(event)
                    else:
                        logger.warning(f"Unknown event type: {event_type}")
                        success = True  # Commit unknown events so they don't block the partition

                    if success:
                        await consumer.commit()
                    else:
                        logger.warning(
                            "Event processing failed — offset NOT committed; will retry on restart"
                        )
                except Exception as e:
                    logger.error(f"Error processing event: {e}")
        finally:
            await consumer.stop()
    except Exception as e:
        logger.error(f"Error in Kafka consumer: {e}")
        raise


@asynccontextmanager
async def lifespan(app: FastAPI):
    """Manage app startup and shutdown"""
    setup_otel()
    await init_dedup_db()

    consumer_task = asyncio.create_task(consume_events())
    logger.info("Notification service started")

    yield

    consumer_task.cancel()
    try:
        await consumer_task
    except asyncio.CancelledError:
        logger.info("Kafka consumer stopped")


app = FastAPI(lifespan=lifespan)


@app.get("/health")
async def health() -> dict[str, str]:
    """Health check endpoint"""
    return {"status": "ok"}
