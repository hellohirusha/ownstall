import { Link } from "react-router-dom";
import { ArrowLeft, Trash2, Minus, Plus, ShoppingBag, Loader2 } from "lucide-react";
import { useState } from "react";
import toast from "react-hot-toast";
import { useCart } from "../../lib/cart";
import { getSessionUser } from "../../lib/session";
import { createCheckoutSession } from "../../lib/checkout";

export function CartPage() {
  const { items, removeItem, updateQuantity, totalItems, totalPrice } =
    useCart();
  const [loading, setLoading] = useState(false);

  const buyer = getSessionUser("buyer");
  const [email, setEmail] = useState(buyer?.email ?? "");

  const handleCheckout = async () => {
    if (!email) {
      toast.error("Enter your email to continue");
      return;
    }
    if (items.length === 0) return;

    setLoading(true);

    try {




      const checkoutURL = await createCheckoutSession(
        items.map((item) => ({
          variantId: item.variantId,
          quantity: item.quantity,
        })),
        email,
      );
      window.location.href = checkoutURL;
    } catch (error) {
      toast.error(
        error instanceof Error ? error.message : "Failed to start checkout",
      );
    } finally {
      setLoading(false);
    }
  };

  if (items.length === 0) {
    return (
      <div className="min-h-screen flex items-center justify-center px-4">
        <div className="text-center">
          <ShoppingBag className="mx-auto h-20 w-20 text-gray-200 mb-4" />
          <h2 className="text-xl font-bold text-gray-900 mb-2">
            Your cart is empty
          </h2>
          <p className="text-gray-500 mb-6">Add some products to get started</p>
          <Link
            to="/stores"
            className="px-6 py-2.5 bg-gray-900 text-white rounded-lg font-medium hover:bg-gray-800"
          >
            Continue shopping
          </Link>
        </div>
      </div>
    );
  }

  return (
    <div className="min-h-screen bg-gray-50">
      <div className="max-w-2xl mx-auto px-4 py-8">
        <Link
          to="/stores"
          className="inline-flex items-center gap-1.5 text-sm text-gray-500
                     hover:text-gray-900 transition-colors mb-4"
        >
          <ArrowLeft size={16} />
          Continue shopping
        </Link>
        <h1 className="text-2xl font-bold text-gray-900 mb-6">
          Cart ({totalItems()} {totalItems() === 1 ? "item" : "items"})
        </h1>


        <div className="bg-white rounded-2xl divide-y divide-gray-100 mb-4 overflow-hidden">
          {items.map((item) => (
            <div key={item.variantId} className="flex gap-3 p-3 sm:gap-4 sm:p-4">

              <div className="h-[4.5rem] w-[4.5rem] bg-gray-100 rounded-xl overflow-hidden flex-shrink-0 sm:h-20 sm:w-20">
                {item.imageUrl && (
                  <img
                    src={item.imageUrl}
                    alt=""
                    className="w-full h-full object-cover"
                  />
                )}
              </div>


              <div className="flex-1 min-w-0 self-center">
                <h3 className="font-medium text-gray-900 truncate">
                  {item.productName}
                </h3>
                {item.variantTitle !== "Default" && (
                  <p className="text-sm text-gray-500">{item.variantTitle}</p>
                )}
                <div className="mt-2 flex flex-wrap items-center justify-between gap-x-2 gap-y-2">
                  <p className="text-sm font-semibold text-gray-900">
                    ${(item.price * item.quantity).toFixed(2)}
                  </p>
                  <div className="flex shrink-0 items-center gap-1.5 sm:gap-2">
                    <button
                      type="button"
                      aria-label={`Decrease ${item.productName} quantity`}
                      onClick={() =>
                        updateQuantity(item.variantId, item.quantity - 1)
                      }
                      className="flex h-8 w-8 items-center justify-center rounded-full
                                 border border-gray-200 text-gray-600 hover:border-gray-400 transition-colors"
                    >
                      <Minus size={12} />
                    </button>
                    <span className="w-5 text-center text-sm font-medium tabular-nums">
                      {item.quantity}
                    </span>
                    <button
                      type="button"
                      aria-label={`Increase ${item.productName} quantity`}
                      onClick={() =>
                        updateQuantity(item.variantId, item.quantity + 1)
                      }
                      className="flex h-8 w-8 items-center justify-center rounded-full
                                 border border-gray-200 text-gray-600 hover:border-gray-400 transition-colors"
                    >
                      <Plus size={12} />
                    </button>
                    <button
                      type="button"
                      aria-label={`Remove ${item.productName} from cart`}
                      onClick={() => removeItem(item.variantId)}
                      className="ml-1 flex h-8 w-8 items-center justify-center rounded-full
                                 text-gray-400 transition-colors hover:bg-red-50 hover:text-red-600"
                    >
                      <Trash2 size={16} />
                    </button>
                  </div>
                </div>
              </div>
            </div>
          ))}
        </div>


        <div className="bg-white rounded-2xl p-5 mb-4">
          <h2 className="font-semibold text-gray-900 mb-4">Order summary</h2>
          <div className="space-y-2 text-sm">
            <div className="flex justify-between text-gray-600">
              <span>Subtotal ({totalItems()} items)</span>
              <span>${totalPrice().toFixed(2)}</span>
            </div>
            <div className="flex justify-between text-gray-600">
              <span>Shipping</span>
              <span className="text-green-600">Free</span>
            </div>
          </div>
          <div className="border-t border-gray-100 mt-3 pt-3 flex justify-between font-bold">
            <span>Total</span>
            <span>${totalPrice().toFixed(2)}</span>
          </div>
        </div>


        <div className="bg-white rounded-2xl p-5">
          {!buyer && (
            <div className="mb-4 p-3 bg-ink-50 border border-ink-200 rounded-lg text-sm text-ink-600">
              Checking out as a guest.{" "}
              <Link
                to="/account/login"
                state={{ from: "/cart" }}
                className="inline-text-link font-medium"
              >
                Sign in
              </Link>{" "}
              to keep this order in your history — or just carry on below.
            </div>
          )}

          <label className="text-sm font-medium text-gray-700 block mb-1">
            Email for order confirmation
          </label>
          <input
            type="email"
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            placeholder="you@example.com"
            className="w-full px-3 py-2 border border-gray-200 rounded-lg text-sm
                       focus:outline-none focus:ring-2 focus:ring-brand-500 mb-4"
          />

          <button
            onClick={handleCheckout}
            disabled={loading || !email}
            className="w-full py-4 bg-gray-900 hover:bg-gray-800 text-white font-semibold
                       rounded-xl transition-colors disabled:opacity-50 disabled:cursor-not-allowed
                       flex items-center justify-center gap-2"
          >
            {loading ? (
              <>
                <Loader2 className="animate-spin" size={20} /> Redirecting to
                payment...
              </>
            ) : (
              `Pay $${totalPrice().toFixed(2)} with Stripe`
            )}
          </button>
          <p className="text-xs text-center text-gray-400 mt-2">
            Secured by Stripe. Your card details are never stored on our
            servers.
          </p>
        </div>
      </div>
    </div>
  );
}
