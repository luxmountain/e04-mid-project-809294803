import { useMemo, useState } from "react";

const PRODUCTS = [
  { sku: "sku_iphone_15", name: "iPhone 15", unitPrice: 25000000, quantity: 1 },
  { sku: "sku_airpods", name: "AirPods", unitPrice: 3500000, quantity: 1 },
];

const CURRENCY = "VND";

function formatMoney(amount) {
  return new Intl.NumberFormat("vi-VN", {
    style: "currency",
    currency: CURRENCY,
    maximumFractionDigits: 0,
  }).format(amount);
}

function buildOrderPayload(customerId, items) {
  const lineItems = items.map((item) => ({
    sku: item.sku,
    quantity: item.quantity,
    unitPrice: { amount: item.unitPrice, currency: CURRENCY },
  }));
  const totalAmount = lineItems.reduce(
    (sum, item) => sum + item.unitPrice.amount * item.quantity,
    0
  );

  return {
    customerId,
    items: lineItems,
    total: { amount: totalAmount, currency: CURRENCY },
  };
}

async function readResponsePayload(response) {
  const text = await response.text();
  if (!text) {
    return { data: null, raw: "" };
  }

  try {
    return { data: JSON.parse(text), raw: text };
  } catch {
    return { data: null, raw: text };
  }
}

export default function App() {
  const [customerId, setCustomerId] = useState("cus_456");
  const [fullName, setFullName] = useState("Nguyen Van A");
  const [email, setEmail] = useState("customer@example.com");
  const [paymentMethod, setPaymentMethod] = useState("card");
  const [cardToken, setCardToken] = useState("tok_demo_visa_4242");
  const [isSubmitting, setIsSubmitting] = useState(false);
  const [result, setResult] = useState(null);
  const [error, setError] = useState("");

  const orderDraft = useMemo(
    () => buildOrderPayload(customerId.trim(), PRODUCTS),
    [customerId]
  );

  const onCheckout = async (event) => {
    event.preventDefault();
    setError("");
    setResult(null);

    if (!customerId.trim()) {
      setError("Customer ID is required.");
      return;
    }
    if (!fullName.trim() || !email.trim()) {
      setError("Please fill full name and email.");
      return;
    }
    if (paymentMethod === "card" && !cardToken.trim()) {
      setError("Card token is required for card payment.");
      return;
    }

    setIsSubmitting(true);
    try {
      const idempotencyKey =
        "ui-" + Date.now() + "-" + Math.random().toString(36).slice(2, 8);

      const response = await fetch("/api/orders", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "Idempotency-Key": idempotencyKey,
          "X-Correlation-ID": crypto.randomUUID(),
        },
        body: JSON.stringify(orderDraft),
      });

      const { data, raw } = await readResponsePayload(response);
      if (!response.ok) {
        const message =
          data?.message ||
          (raw ? `HTTP ${response.status}: ${raw}` : `HTTP ${response.status}`);
        throw new Error(message);
      }
      if (!data) {
        throw new Error(
          "Backend returned non-JSON response. Please check gateway/service logs."
        );
      }

      setResult({
        ...data,
        idempotencyKey,
        paymentMethod,
      });
    } catch (err) {
      setError(err.message || "Unexpected error.");
    } finally {
      setIsSubmitting(false);
    }
  };

  return (
    <main className="min-h-screen bg-gradient-to-b from-slate-950 via-slate-900 to-slate-950 p-6 text-slate-100">
      <div className="mx-auto grid w-full max-w-6xl gap-6 lg:grid-cols-[1.2fr_0.8fr]">
        <section className="rounded-2xl border border-slate-800 bg-slate-900/60 p-6 shadow-2xl shadow-slate-950/50">
          <p className="mb-2 text-sm text-emerald-300">E-commerce Checkout</p>
          <h1 className="mb-6 text-3xl font-semibold tracking-tight">
            Complete your order
          </h1>

          <form className="space-y-6" onSubmit={onCheckout}>
            <div className="grid gap-4 md:grid-cols-2">
              <label className="space-y-2">
                <span className="text-sm text-slate-300">Customer ID</span>
                <input
                  className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 outline-none ring-emerald-500 transition focus:ring-2"
                  value={customerId}
                  onChange={(e) => setCustomerId(e.target.value)}
                />
              </label>
              <label className="space-y-2">
                <span className="text-sm text-slate-300">Full Name</span>
                <input
                  className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 outline-none ring-emerald-500 transition focus:ring-2"
                  value={fullName}
                  onChange={(e) => setFullName(e.target.value)}
                />
              </label>
            </div>

            <label className="block space-y-2">
              <span className="text-sm text-slate-300">Email</span>
              <input
                type="email"
                className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 outline-none ring-emerald-500 transition focus:ring-2"
                value={email}
                onChange={(e) => setEmail(e.target.value)}
              />
            </label>

            <div className="space-y-3">
              <p className="text-sm text-slate-300">Payment Method</p>
              <div className="grid gap-3 sm:grid-cols-2">
                <button
                  type="button"
                  className={`rounded-lg border px-3 py-2 text-left transition ${
                    paymentMethod === "card"
                      ? "border-emerald-500 bg-emerald-500/10"
                      : "border-slate-700 bg-slate-950"
                  }`}
                  onClick={() => setPaymentMethod("card")}
                >
                  <p className="font-medium">Card</p>
                  <p className="text-xs text-slate-400">Online payment</p>
                </button>
                <button
                  type="button"
                  className={`rounded-lg border px-3 py-2 text-left transition ${
                    paymentMethod === "cod"
                      ? "border-emerald-500 bg-emerald-500/10"
                      : "border-slate-700 bg-slate-950"
                  }`}
                  onClick={() => setPaymentMethod("cod")}
                >
                  <p className="font-medium">Cash on Delivery</p>
                  <p className="text-xs text-slate-400">Pay when delivered</p>
                </button>
              </div>
            </div>

            {paymentMethod === "card" && (
              <label className="block space-y-2">
                <span className="text-sm text-slate-300">Card Token (demo)</span>
                <input
                  className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 outline-none ring-emerald-500 transition focus:ring-2"
                  value={cardToken}
                  onChange={(e) => setCardToken(e.target.value)}
                />
              </label>
            )}

            <button
              type="submit"
              disabled={isSubmitting}
              className="w-full rounded-lg bg-emerald-500 px-4 py-3 font-semibold text-slate-950 transition hover:bg-emerald-400 disabled:cursor-not-allowed disabled:bg-emerald-800"
            >
              {isSubmitting ? "Processing checkout..." : "Place order"}
            </button>
          </form>
        </section>

        <aside className="space-y-6">
          <section className="rounded-2xl border border-slate-800 bg-slate-900/60 p-6">
            <h2 className="mb-4 text-xl font-semibold">Order Summary</h2>
            <div className="space-y-3">
              {PRODUCTS.map((item) => (
                <div key={item.sku} className="flex items-center justify-between text-sm">
                  <div>
                    <p className="font-medium">{item.name}</p>
                    <p className="text-slate-400">
                      {item.sku} · x{item.quantity}
                    </p>
                  </div>
                  <p>{formatMoney(item.unitPrice * item.quantity)}</p>
                </div>
              ))}
            </div>
            <div className="mt-4 border-t border-slate-700 pt-4 text-sm">
              <div className="flex items-center justify-between">
                <span className="text-slate-300">Total</span>
                <span className="text-lg font-semibold text-emerald-300">
                  {formatMoney(orderDraft.total.amount)}
                </span>
              </div>
            </div>
          </section>

          {error && (
            <section className="rounded-xl border border-red-800 bg-red-950/40 p-4 text-sm text-red-200">
              <p className="font-medium">Checkout failed</p>
              <p>{error}</p>
            </section>
          )}

          {result && (
            <section className="rounded-xl border border-emerald-800 bg-emerald-950/30 p-4 text-sm text-emerald-100">
              <p className="mb-2 text-base font-semibold">Order submitted</p>
              <p>Order ID: {result.orderId}</p>
              <p>Status: {result.status}</p>
              {result.invoiceId && <p>Invoice ID: {result.invoiceId}</p>}
              <p>Payment method: {result.paymentMethod.toUpperCase()}</p>
              <p className="mt-2 text-emerald-300">Idempotency-Key: {result.idempotencyKey}</p>
            </section>
          )}
        </aside>
      </div>
    </main>
  );
}
