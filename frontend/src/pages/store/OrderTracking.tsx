import { useState } from "react";
import type { FormEvent } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { ArrowLeft, Package, Search, Truck } from "lucide-react";

interface TrackedOrderItem {
  product_name: string;
  variant_title: string;
  quantity: number;
  total_price: number;
}

interface TrackedOrder {
  order_number: string;
  status: string;
  store_name: string;
  total: number;
  created_at: string;
  tracking_number?: string | null;
  tracking_carrier?: string | null;
  shipped_at?: string | null;
  delivered_at?: string | null;
  items: TrackedOrderItem[];
}

const API_URL = (
  process.env.REACT_APP_API_URL || "http://localhost:8080"
).replace(/\/+$/, "");

const STATUS: Record<string, { label: string; style: string }> = {
  pending: { label: "Awaiting payment", style: "bg-ink-100 text-ink-700" },
  paid: { label: "Payment confirmed", style: "bg-green-100 text-green-700" },
  processing: { label: "Being prepared", style: "bg-blue-100 text-blue-700" },
  shipped: { label: "Shipped", style: "bg-violet-100 text-violet-700" },
  delivered: { label: "Delivered", style: "bg-green-100 text-green-700" },
  cancelled: { label: "Cancelled", style: "bg-red-100 text-red-700" },
  refunded: { label: "Refunded", style: "bg-amber-100 text-amber-800" },
  failed: { label: "Payment failed", style: "bg-red-100 text-red-700" },
};

function formatDate(value: string) {
  return new Date(value).toLocaleString(undefined, {
    year: "numeric",
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
  });
}

export function OrderTrackingPage() {
  const [params] = useSearchParams();
  const [orderNumber, setOrderNumber] = useState(
    params.get("order_number") ?? "",
  );
  const [email, setEmail] = useState("");
  const [order, setOrder] = useState<TrackedOrder | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setError("");
    setOrder(null);
    setLoading(true);

    try {
      const response = await fetch(`${API_URL}/api/orders/track`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          order_number: orderNumber.trim(),
          email: email.trim(),
        }),
      });
      const body = await response.json();

      if (!response.ok) {
        setError(
          body.error || "We couldn't find an order matching those details.",
        );
        return;
      }

      setOrder(body as TrackedOrder);
    } catch {
      setError("Order tracking is temporarily unavailable. Please try again.");
    } finally {
      setLoading(false);
    }
  };

  const status = order ? STATUS[order.status] : null;

  return (
    <div className="max-w-3xl mx-auto px-4 py-10 sm:py-14">
      <Link
        to="/stores"
        className="inline-flex items-center gap-1.5 text-sm text-ink-500 hover:text-ink-900 mb-6"
      >
        <ArrowLeft size={16} />
        Browse stalls
      </Link>

      <header className="mb-8">
        <div className="w-12 h-12 rounded-xl bg-brand-50 text-brand-700 flex items-center justify-center mb-4">
          <Package size={22} />
        </div>
        <h1 className="text-3xl font-bold text-ink-900 tracking-tight">
          Track your order
        </h1>
        <p className="text-ink-500 mt-2 max-w-xl">
          Enter the order number from your confirmation email and the email used
          at checkout. No account is needed.
        </p>
      </header>

      <form
        onSubmit={handleSubmit}
        className="rounded-2xl border border-ink-200 bg-white p-5 sm:p-6 shadow-card space-y-4"
      >
        <div>
          <label
            htmlFor="order-number"
            className="block text-sm font-medium text-ink-700 mb-1.5"
          >
            Order number
          </label>
          <input
            id="order-number"
            type="text"
            value={orderNumber}
            onChange={(event) => setOrderNumber(event.target.value)}
            placeholder="#A1B2C3D4"
            autoComplete="off"
            maxLength={9}
            required
            className="w-full px-3.5 py-3 rounded-lg border border-ink-200 text-ink-900 font-mono
                       focus:outline-none focus:ring-2 focus:ring-brand-500 focus:border-transparent"
          />
        </div>

        <div>
          <label
            htmlFor="checkout-email"
            className="block text-sm font-medium text-ink-700 mb-1.5"
          >
            Email used at checkout
          </label>
          <input
            id="checkout-email"
            type="email"
            value={email}
            onChange={(event) => setEmail(event.target.value)}
            placeholder="you@example.com"
            autoComplete="email"
            maxLength={254}
            required
            className="w-full px-3.5 py-3 rounded-lg border border-ink-200 text-ink-900
                       focus:outline-none focus:ring-2 focus:ring-brand-500 focus:border-transparent"
          />
        </div>

        <button
          type="submit"
          disabled={loading}
          className="inline-flex items-center justify-center gap-2 w-full sm:w-auto px-5 py-3
                     bg-brand-600 hover:bg-brand-700 text-white text-sm font-semibold rounded-lg
                     transition-colors disabled:opacity-60 disabled:cursor-wait"
        >
          <Search size={16} />
          {loading ? "Looking up order..." : "Track order"}
        </button>
      </form>

      {error && (
        <div
          role="alert"
          className="mt-5 rounded-xl border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700"
        >
          {error}
        </div>
      )}

      {order && (
        <section
          aria-live="polite"
          className="mt-6 rounded-2xl border border-ink-200 bg-white p-5 sm:p-6 shadow-card"
        >
          <header className="flex flex-wrap items-start justify-between gap-4 pb-5 border-b border-ink-100">
            <div>
              <p className="text-xs font-semibold uppercase tracking-wider text-ink-400">
                {order.order_number}
              </p>
              <h2 className="text-xl font-bold text-ink-900 mt-1">
                {order.store_name}
              </h2>
              <p className="text-sm text-ink-500 mt-1">
                Placed {formatDate(order.created_at)}
              </p>
            </div>
            <span
              className={`inline-flex rounded-full px-3 py-1 text-xs font-semibold ${
                status?.style ?? "bg-ink-100 text-ink-700"
              }`}
            >
              {status?.label ?? order.status}
            </span>
          </header>

          <div className="py-4 border-b border-ink-100">
            <h3 className="text-sm font-semibold text-ink-900 mb-2">Items</h3>
            <ul className="divide-y divide-ink-100">
              {order.items.map((item, index) => (
                <li
                  key={`${item.product_name}-${index}`}
                  className="flex items-center gap-3 py-3"
                >
                  <div className="w-10 h-10 rounded-lg bg-ink-50 text-ink-400 flex items-center justify-center flex-shrink-0">
                    <Package size={16} />
                  </div>
                  <div className="flex-1 min-w-0">
                    <p className="text-sm font-medium text-ink-900 truncate">
                      {item.product_name}
                    </p>
                    {item.variant_title && item.variant_title !== "Default" && (
                      <p className="text-xs text-ink-500">{item.variant_title}</p>
                    )}
                  </div>
                  <span className="text-sm text-ink-500">×{item.quantity}</span>
                  <span className="text-sm font-medium text-ink-900 w-20 text-right">
                    ${item.total_price.toFixed(2)}
                  </span>
                </li>
              ))}
            </ul>
            <div className="flex justify-between font-bold text-ink-900 pt-3">
              <span>Total</span>
              <span>${order.total.toFixed(2)}</span>
            </div>
          </div>

          <div className="pt-4">
            <div className="flex items-center gap-2 text-sm font-semibold text-ink-900">
              <Truck size={17} />
              Shipping
            </div>
            {order.tracking_number ? (
              <div className="mt-2 text-sm text-ink-600">
                {order.tracking_carrier && <p>{order.tracking_carrier}</p>}
                <p>
                  Tracking number:{" "}
                  <span className="font-mono font-medium text-ink-900">
                    {order.tracking_number}
                  </span>
                </p>
                {order.shipped_at && (
                  <p className="mt-1">Shipped {formatDate(order.shipped_at)}</p>
                )}
                {order.delivered_at && (
                  <p className="mt-1">Delivered {formatDate(order.delivered_at)}</p>
                )}
              </div>
            ) : (
              <p className="mt-2 text-sm text-ink-500">
                Shipping details will appear here when the stall adds them.
              </p>
            )}
          </div>
        </section>
      )}
    </div>
  );
}
