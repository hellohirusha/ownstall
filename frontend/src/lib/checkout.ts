import { getAccessToken } from "./session";

export interface CheckoutItem {
  variantId: string;
  quantity: number;
}

const API_URL = process.env.REACT_APP_API_URL || "http://localhost:8080";

export async function createCheckoutSession(
  items: CheckoutItem[],
  customerEmail: string,
  options: { buyNow?: boolean; cancelUrl?: string } = {},
): Promise<string> {
  const token = getAccessToken("buyer");
  const response = await fetch(`${API_URL}/api/checkout/session`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
    body: JSON.stringify({
      items: items.map((item) => ({
        variant_id: item.variantId,
        quantity: item.quantity,
      })),
      customer_email: customerEmail,
      buy_now: options.buyNow ?? false,
      cancel_url: options.cancelUrl,
    }),
  });

  const data = await response.json().catch(() => ({}));
  if (!response.ok) {
    throw new Error(data.error || "Checkout failed");
  }
  if (typeof data.checkout_url !== "string" || !data.checkout_url) {
    throw new Error("Checkout did not return a payment link");
  }

  return data.checkout_url;
}
