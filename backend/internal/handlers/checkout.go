package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stripe/stripe-go/v76"
	"github.com/stripe/stripe-go/v76/checkout/session"
	"github.com/stripe/stripe-go/v76/webhook"

	appMiddleware "github.com/hellohirusha/ownstall/internal/middleware"
	"github.com/hellohirusha/ownstall/internal/services"
	"github.com/hellohirusha/ownstall/pkg/telemetry"
)

type CheckoutHandler struct {
	DB            *pgxpool.Pool
	Email         *services.EmailService
	Manufacturing *services.ManufacturingService
	Push          *services.PushService
}

type CartItem struct {
	VariantID string `json:"variant_id"`
	Quantity  int    `json:"quantity"`
}

func (h *CheckoutHandler) CreateCheckoutSession(w http.ResponseWriter, r *http.Request) {

	buyerID := appMiddleware.GetBuyerID(r.Context())

	var req struct {
		Items         []CartItem `json:"items"`
		SuccessURL    string     `json:"success_url"`
		CancelURL     string     `json:"cancel_url"`
		CustomerEmail string     `json:"customer_email"`
		BuyNow        bool       `json:"buy_now"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid request"}`, http.StatusBadRequest)
		return
	}

	if len(req.Items) == 0 {
		http.Error(w, `{"error":"cart is empty"}`, http.StatusBadRequest)
		return
	}

	if strings.TrimSpace(req.CustomerEmail) == "" {
		http.Error(w, `{"error":"an email address is required"}`, http.StatusBadRequest)
		return
	}

	tenantID, err := h.resolveCartTenant(r.Context(), req.Items)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusBadRequest)
		return
	}

	stripe.Key = os.Getenv("STRIPE_SECRET_KEY")

	var lineItems []*stripe.CheckoutSessionLineItemParams

	for _, item := range req.Items {

		var variantTitle, productName string
		var price float64

		err := h.DB.QueryRow(r.Context(), `
            SELECT
                v.title,
                v.price,
                p.name
            FROM product_variants v
            JOIN products p ON p.id = v.product_id
            WHERE v.id = $1
        `, item.VariantID).Scan(&variantTitle, &price, &productName)

		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":"variant %s not found"}`, item.VariantID), http.StatusBadRequest)
			return
		}

		name := productName
		if variantTitle != "Default" {
			name = fmt.Sprintf("%s — %s", productName, variantTitle)
		}

		lineItems = append(lineItems, &stripe.CheckoutSessionLineItemParams{
			PriceData: &stripe.CheckoutSessionLineItemPriceDataParams{
				Currency: stripe.String("usd"),
				ProductData: &stripe.CheckoutSessionLineItemPriceDataProductDataParams{
					Name: stripe.String(name),
				},

				UnitAmount: stripe.Int64(int64(price * 100)),
			},
			Quantity: stripe.Int64(int64(item.Quantity)),
		})
	}

	cancelURL := req.CancelURL
	if cancelURL == "" {
		cancelURL = fmt.Sprintf("%s/cart", os.Getenv("FRONTEND_URL"))
	}

	orderID, err := h.createPendingOrder(r.Context(), tenantID, buyerID, req.CustomerEmail, req.Items)
	if err != nil {
		http.Error(w, `{"error":"failed to create order"}`, http.StatusInternalServerError)
		return
	}

	successURL := req.SuccessURL
	if successURL == "" {
		successURL = fmt.Sprintf("%s/order/success?session_id={CHECKOUT_SESSION_ID}&order_id=%s",
			strings.TrimRight(os.Getenv("FRONTEND_URL"), "/"), orderID)
		if req.BuyNow {
			successURL += "&preserve_cart=true"
		}
	}

	params := &stripe.CheckoutSessionParams{
		PaymentMethodTypes: stripe.StringSlice([]string{"card"}),
		LineItems:          lineItems,
		Mode:               stripe.String(string(stripe.CheckoutSessionModePayment)),
		SuccessURL:         stripe.String(successURL),
		CancelURL:          stripe.String(cancelURL),
		CustomerEmail:      stripe.String(req.CustomerEmail),

		Metadata: map[string]string{
			"tenant_id": tenantID,
			"buyer_id":  buyerID,
		},
	}

	params.Metadata["order_id"] = orderID

	s, err := session.New(params)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"stripe error: %s"}`, err.Error()), http.StatusInternalServerError)
		return
	}

	if _, err := h.DB.Exec(r.Context(),
		"UPDATE orders SET stripe_session_id = $1 WHERE id = $2",
		s.ID, orderID,
	); err != nil {
		fmt.Printf("ERROR: failed to store session id on order %s: %v\n", orderID, err)
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"session_id":   s.ID,
		"checkout_url": s.URL,
		"order_id":     orderID,
	})
}

func (h *CheckoutHandler) resolveCartTenant(ctx context.Context, items []CartItem) (string, error) {
	variantIDs := make([]string, 0, len(items))
	for _, item := range items {
		if item.Quantity <= 0 {
			return "", fmt.Errorf("quantity must be at least 1")
		}
		variantIDs = append(variantIDs, item.VariantID)
	}

	rows, err := h.DB.Query(ctx, `
        SELECT DISTINCT p.tenant_id
        FROM product_variants v
        JOIN products p ON p.id = v.product_id
        WHERE v.id = ANY($1::uuid[])
    `, variantIDs)
	if err != nil {
		return "", fmt.Errorf("could not look up cart items")
	}
	defer rows.Close()

	var tenantIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return "", fmt.Errorf("could not look up cart items")
		}
		tenantIDs = append(tenantIDs, id)
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("could not look up cart items")
	}

	switch len(tenantIDs) {
	case 0:
		return "", fmt.Errorf("none of the items in your cart are available")
	case 1:

	default:
		return "", fmt.Errorf("your cart mixes items from different stalls — please check out one stall at a time")
	}

	tenantID := tenantIDs[0]

	var status string
	var isActive, canAcceptOrders bool
	err = h.DB.QueryRow(ctx,
		`SELECT status, is_active, can_accept_orders FROM tenants WHERE id = $1`,
		tenantID,
	).Scan(&status, &isActive, &canAcceptOrders)
	if err != nil {
		return "", fmt.Errorf("this stall is not available")
	}

	if status != "approved" || !isActive || !canAcceptOrders {
		return "", fmt.Errorf("this stall is not currently accepting orders")
	}

	return tenantID, nil
}

func (h *CheckoutHandler) createPendingOrder(
	ctx context.Context,
	tenantID, buyerID, customerEmail string,
	items []CartItem,
) (string, error) {
	tx, err := h.DB.Begin(ctx)
	if err != nil {
		return "", err
	}

	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx,
		"SELECT set_config('app.current_tenant_id', $1, true)", tenantID,
	); err != nil {
		return "", fmt.Errorf("failed to set tenant context: %w", err)
	}

	var buyerIDArg interface{}
	if buyerID != "" {
		buyerIDArg = buyerID
	}

	var orderID string
	err = tx.QueryRow(ctx, `
        INSERT INTO orders (tenant_id, buyer_id, customer_email, status, subtotal, total)
        VALUES ($1, $2, $3, 'pending', 0, 0)
        RETURNING id
    `, tenantID, buyerIDArg, customerEmail).Scan(&orderID)
	if err != nil {
		return "", fmt.Errorf("failed to insert order: %w", err)
	}

	var subtotal float64
	for _, item := range items {
		var (
			productID    string
			variantTitle string
			sku          string
			unitPrice    float64
			productName  string
			imageURL     *string
		)
		err = tx.QueryRow(ctx, `
            SELECT v.product_id, v.title, v.sku, v.price, p.name,
                   (SELECT url FROM product_images
                    WHERE product_id = p.id AND position = 0 LIMIT 1)
            FROM product_variants v
            JOIN products p ON p.id = v.product_id
            WHERE v.id = $1
        `, item.VariantID).Scan(
			&productID, &variantTitle, &sku, &unitPrice, &productName, &imageURL,
		)
		if err != nil {
			return "", fmt.Errorf("variant %s lookup failed: %w", item.VariantID, err)
		}

		lineTotal := unitPrice * float64(item.Quantity)
		subtotal += lineTotal

		_, err = tx.Exec(ctx, `
            INSERT INTO order_items
                (order_id, product_id, variant_id, product_name, variant_title,
                 sku, quantity, unit_price, total_price, image_url)
            VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
        `, orderID, productID, item.VariantID, productName, variantTitle,
			sku, item.Quantity, unitPrice, lineTotal, imageURL)
		if err != nil {
			return "", fmt.Errorf("failed to insert order item: %w", err)
		}
	}

	if _, err = tx.Exec(ctx,
		"UPDATE orders SET subtotal = $1, total = $2 WHERE id = $3",
		subtotal, subtotal, orderID,
	); err != nil {
		return "", fmt.Errorf("failed to update order totals: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return "", err
	}

	return orderID, nil
}

func (h *CheckoutHandler) HandleStripeWebhook(w http.ResponseWriter, r *http.Request) {

	payload, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "failed to read body", http.StatusBadRequest)
		return
	}

	webhookSecret := os.Getenv("STRIPE_WEBHOOK_SECRET")

	event, err := webhook.ConstructEventWithOptions(
		payload,
		r.Header.Get("Stripe-Signature"),
		webhookSecret,
		webhook.ConstructEventOptions{IgnoreAPIVersionMismatch: true},
	)
	if err != nil {

		http.Error(w, "invalid signature", http.StatusBadRequest)
		return
	}

	switch event.Type {

	case "checkout.session.completed":

		var s stripe.CheckoutSession
		if err := json.Unmarshal(event.Data.Raw, &s); err != nil {
			http.Error(w, "failed to parse session", http.StatusBadRequest)
			return
		}

		orderID := s.Metadata["order_id"]
		if orderID == "" {

			fmt.Printf("WARNING: no order_id in Stripe session metadata %s\n", s.ID)
			w.WriteHeader(http.StatusOK)
			return
		}

		var paymentIntentID string
		if s.PaymentIntent != nil {
			paymentIntentID = s.PaymentIntent.ID
		}

		_, err := h.DB.Exec(r.Context(), `
            UPDATE orders
            SET status = 'paid',
                paid_at = NOW(),
                stripe_payment_id = $1,
                customer_email = $2
            WHERE id = $3 AND status = 'pending'
        `, paymentIntentID, s.CustomerEmail, orderID)

		if err != nil {
			fmt.Printf("ERROR: failed to update order %s: %v\n", orderID, err)
			http.Error(w, "database error", http.StatusInternalServerError)
			return
		}

		telemetry.OrdersTotal.WithLabelValues("paid").Inc()
		telemetry.OrderValueUSD.Observe(float64(s.AmountTotal) / 100)

		go h.decrementInventory(orderID)

		tenantID := s.Metadata["tenant_id"]

		if h.Email != nil && h.Email.Queue != nil {
			go func() {
				if err := h.Email.SendOrderConfirmation(context.Background(), tenantID, orderID); err != nil {
					fmt.Printf("ERROR: order confirmation for %s failed: %v\n", orderID, err)
				}
			}()
		} else {
			fmt.Printf("WARNING: queue unavailable, skipping confirmation email for order %s\n", orderID)
		}

		if h.Manufacturing != nil && tenantID != "" {
			go func() {
				if err := h.Manufacturing.EnqueueOrder(context.Background(), tenantID, orderID); err != nil {
					fmt.Printf("ERROR: failed to enqueue order %s for production: %v\n", orderID, err)
				}
			}()
		}

		if h.Push != nil && tenantID != "" {
			orderTotal := float64(s.AmountTotal) / 100
			customer := s.CustomerEmail
			go func() {
				if err := h.Push.NotifyTenant(context.Background(), tenantID,
					"New order 🎉",
					fmt.Sprintf("$%.2f from %s", orderTotal, customer),
					map[string]string{"type": "order", "order_id": orderID},
				); err != nil {
					fmt.Printf("ERROR: order push for %s failed: %v\n", orderID, err)
				}
			}()
		}

		fmt.Printf("Order %s paid via Stripe session %s\n", orderID, s.ID)

	case "checkout.session.expired":

		var s stripe.CheckoutSession
		if err := json.Unmarshal(event.Data.Raw, &s); err != nil {
			fmt.Printf("ERROR: failed to parse expired session: %v\n", err)
			break
		}

		if orderID := s.Metadata["order_id"]; orderID != "" {
			if _, err := h.DB.Exec(r.Context(),
				"UPDATE orders SET status = 'failed' WHERE id = $1 AND status = 'pending'",
				orderID,
			); err != nil {
				fmt.Printf("ERROR: failed to mark order %s as failed: %v\n", orderID, err)
			}
		}

	case "payment_intent.payment_failed":

		fmt.Printf("Payment failed: %s\n", event.ID)

	default:

		fmt.Printf("Unhandled Stripe event: %s\n", event.Type)
	}

	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"received":true}`))
}

func (h *CheckoutHandler) decrementInventory(orderID string) {
	ctx := context.Background()
	rows, err := h.DB.Query(ctx, `
        SELECT variant_id, quantity FROM order_items WHERE order_id = $1
    `, orderID)
	if err != nil {
		return
	}
	defer rows.Close()

	for rows.Next() {
		var variantID string
		var quantity int
		if err := rows.Scan(&variantID, &quantity); err != nil {
			fmt.Printf("ERROR: failed to scan order item: %v\n", err)
			continue
		}

		if _, err := h.DB.Exec(ctx, `
            UPDATE product_variants
            SET stock_quantity = GREATEST(stock_quantity - $1, 0)
            WHERE id = $2 AND track_inventory = true
        `, quantity, variantID); err != nil {
			fmt.Printf("ERROR: failed to decrement inventory for variant %s: %v\n", variantID, err)
		}
	}
}
