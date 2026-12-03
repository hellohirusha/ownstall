package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type OrderTrackingHandler struct {
	DB *pgxpool.Pool
}

type trackOrderRequest struct {
	OrderNumber string `json:"order_number"`
	Email       string `json:"email"`
}

type trackedOrder struct {
	OrderNumber     string             `json:"order_number"`
	Status          string             `json:"status"`
	StoreName       string             `json:"store_name"`
	Total           float64            `json:"total"`
	CreatedAt       time.Time          `json:"created_at"`
	TrackingNumber  *string            `json:"tracking_number,omitempty"`
	TrackingCarrier *string            `json:"tracking_carrier,omitempty"`
	ShippedAt       *time.Time         `json:"shipped_at,omitempty"`
	DeliveredAt     *time.Time         `json:"delivered_at,omitempty"`
	Items           []trackedOrderItem `json:"items"`
}

type trackedOrderItem struct {
	ProductName  string  `json:"product_name"`
	VariantTitle string  `json:"variant_title"`
	Quantity     int32   `json:"quantity"`
	TotalPrice   float64 `json:"total_price"`
}

func (h *OrderTrackingHandler) Track(w http.ResponseWriter, r *http.Request) {
	var req trackOrderRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		writeOrderTrackingError(w, http.StatusBadRequest, "Enter a valid order number and checkout email.")
		return
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		writeOrderTrackingError(w, http.StatusBadRequest, "Enter a valid order number and checkout email.")
		return
	}

	orderNumber := strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(req.OrderNumber)), "#")
	email := strings.TrimSpace(req.Email)
	if !validGuestOrderNumber(orderNumber) || len(email) > 254 ||
		strings.Count(email, "@") != 1 || strings.HasPrefix(email, "@") || strings.HasSuffix(email, "@") {
		writeOrderTrackingError(w, http.StatusBadRequest, "Enter a valid order number and checkout email.")
		return
	}

	rows, err := h.DB.Query(r.Context(), `
		SELECT o.id, o.status, t.name, o.total, o.created_at,
		       o.tracking_number, o.tracking_carrier, o.shipped_at, o.delivered_at
		FROM orders o
		JOIN tenants t ON t.id = o.tenant_id
		WHERE UPPER(SUBSTRING(o.id::text, 1, 8)) = $1
		  AND LOWER(BTRIM(o.customer_email)) = LOWER($2)
		ORDER BY o.created_at DESC
		LIMIT 2
	`, orderNumber, email)
	if err != nil {
		writeOrderTrackingError(w, http.StatusInternalServerError, "Order tracking is temporarily unavailable.")
		return
	}
	defer rows.Close()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			writeOrderTrackingError(w, http.StatusInternalServerError, "Order tracking is temporarily unavailable.")
			return
		}
		writeOrderTrackingError(w, http.StatusNotFound, "We couldn't find an order matching those details.")
		return
	}

	var orderID string
	order := trackedOrder{OrderNumber: "#" + orderNumber, Items: []trackedOrderItem{}}
	if err := rows.Scan(
		&orderID, &order.Status, &order.StoreName, &order.Total, &order.CreatedAt,
		&order.TrackingNumber, &order.TrackingCarrier, &order.ShippedAt, &order.DeliveredAt,
	); err != nil {
		writeOrderTrackingError(w, http.StatusInternalServerError, "Order tracking is temporarily unavailable.")
		return
	}
	if rows.Next() {
		writeOrderTrackingError(w, http.StatusConflict, "More than one order matches these details. Contact the stall for help.")
		return
	}
	if err := rows.Err(); err != nil {
		writeOrderTrackingError(w, http.StatusInternalServerError, "Order tracking is temporarily unavailable.")
		return
	}
	rows.Close()

	itemRows, err := h.DB.Query(r.Context(), `
		SELECT product_name, variant_title, quantity, total_price
		FROM order_items
		WHERE order_id = $1
		ORDER BY created_at ASC
	`, orderID)
	if err != nil {
		writeOrderTrackingError(w, http.StatusInternalServerError, "Order tracking is temporarily unavailable.")
		return
	}
	defer itemRows.Close()
	for itemRows.Next() {
		var item trackedOrderItem
		if err := itemRows.Scan(&item.ProductName, &item.VariantTitle, &item.Quantity, &item.TotalPrice); err != nil {
			writeOrderTrackingError(w, http.StatusInternalServerError, "Order tracking is temporarily unavailable.")
			return
		}
		order.Items = append(order.Items, item)
	}
	if err := itemRows.Err(); err != nil {
		writeOrderTrackingError(w, http.StatusInternalServerError, "Order tracking is temporarily unavailable.")
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewEncoder(w).Encode(order); err != nil {
		return
	}
}

func validGuestOrderNumber(orderNumber string) bool {
	if len(orderNumber) != 8 {
		return false
	}
	for _, char := range orderNumber {
		if (char < '0' || char > '9') && (char < 'A' || char > 'F') {
			return false
		}
	}
	return true
}

func writeOrderTrackingError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}
