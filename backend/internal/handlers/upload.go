package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"

	appMiddleware "github.com/hellohirusha/ownstall/internal/middleware"
	"github.com/hellohirusha/ownstall/pkg/storage"
)

type UploadHandler struct {
	Storage *storage.CloudinaryService
}

func (h *UploadHandler) UploadProductImage(w http.ResponseWriter, r *http.Request) {

	tenantID := appMiddleware.GetTenantID(r.Context())
	if tenantID == "" {
		http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
		return
	}

	if err := r.ParseMultipartForm(10 << 20); err != nil {
		http.Error(w, `{"error":"file too large — max 10MB"}`, http.StatusBadRequest)
		return
	}

	file, _, err := r.FormFile("image")
	if err != nil {
		http.Error(w, `{"error":"no image file in request"}`, http.StatusBadRequest)
		return
	}
	defer func() { _ = file.Close() }()

	folder := fmt.Sprintf("ownstall/products/%s", tenantID)
	result, err := h.Storage.UploadImage(r.Context(), file, folder)
	if err != nil {
		http.Error(w, `{"error":"upload failed"}`, http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"url":    result.URL,
		"width":  result.Width,
		"height": result.Height,
	})
}

func (h *UploadHandler) GetPresignedURL(w http.ResponseWriter, r *http.Request) {
	tenantID := appMiddleware.GetTenantID(r.Context())
	folder := fmt.Sprintf("ownstall/products/%s", tenantID)

	params := h.Storage.GeneratePresignedURL(folder)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(params)
}
