package middleware

import (
	"context"
	"net/http"
	"strings"

	"github.com/hellohirusha/ownstall/internal/auth"
)

type contextKey string

const (
	ContextKeyUserID   contextKey = "userID"
	ContextKeyTenantID contextKey = "tenantID"
	ContextKeyEmail    contextKey = "email"
	ContextKeyRole     contextKey = "role"
	ContextKeyScope    contextKey = "scope"
	ContextKeyBuyerID  contextKey = "buyerID"
	ContextKeyAdminID  contextKey = "adminID"
)

func AuthRequired(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		authHeader := r.Header.Get("Authorization")
		if authHeader == "" {
			http.Error(w, `{"error":"authorization header required"}`, http.StatusUnauthorized)
			return
		}

		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || parts[0] != "Bearer" {
			http.Error(w, `{"error":"invalid authorization format"}`, http.StatusUnauthorized)
			return
		}

		claims, err := auth.ValidateToken(parts[1])
		if err != nil {
			http.Error(w, `{"error":"invalid or expired token"}`, http.StatusUnauthorized)
			return
		}

		if claims.Type != "access" {
			http.Error(w, `{"error":"invalid token type"}`, http.StatusUnauthorized)
			return
		}

		if claims.ScopeOf() != auth.ScopeTenant {
			http.Error(w, `{"error":"wrong token audience"}`, http.StatusForbidden)
			return
		}

		next.ServeHTTP(w, r.WithContext(claimsContext(r.Context(), claims)))
	})
}

func claimsContext(ctx context.Context, claims *auth.Claims) context.Context {
	scope := claims.ScopeOf()

	ctx = context.WithValue(ctx, ContextKeyEmail, claims.Email)
	ctx = context.WithValue(ctx, ContextKeyScope, scope)

	switch scope {
	case auth.ScopeBuyer:
		ctx = context.WithValue(ctx, ContextKeyBuyerID, claims.UserID)
	case auth.ScopeAdmin:
		ctx = context.WithValue(ctx, ContextKeyAdminID, claims.UserID)
	default:
		ctx = context.WithValue(ctx, ContextKeyUserID, claims.UserID)
		ctx = context.WithValue(ctx, ContextKeyTenantID, claims.TenantID)
		ctx = context.WithValue(ctx, ContextKeyRole, claims.Role)
	}

	return ctx
}

func scopedAuthRequired(scope string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			parts := strings.SplitN(r.Header.Get("Authorization"), " ", 2)
			if len(parts) != 2 || parts[0] != "Bearer" {
				http.Error(w, `{"error":"authorization header required"}`, http.StatusUnauthorized)
				return
			}

			claims, err := auth.ValidateToken(parts[1])
			if err != nil {
				http.Error(w, `{"error":"invalid or expired token"}`, http.StatusUnauthorized)
				return
			}

			if claims.Type != "access" {
				http.Error(w, `{"error":"invalid token type"}`, http.StatusUnauthorized)
				return
			}

			if claims.ScopeOf() != scope {
				http.Error(w, `{"error":"wrong token audience"}`, http.StatusForbidden)
				return
			}

			next.ServeHTTP(w, r.WithContext(claimsContext(r.Context(), claims)))
		})
	}
}

var BuyerRequired = scopedAuthRequired(auth.ScopeBuyer)

var PlatformAdminRequired = scopedAuthRequired(auth.ScopeAdmin)

func AuthOptional(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) == 2 && parts[0] == "Bearer" {

			if claims, err := auth.ValidateToken(parts[1]); err == nil && claims.Type == "access" {
				r = r.WithContext(claimsContext(r.Context(), claims))
			}
		}
		next.ServeHTTP(w, r)
	})
}

func GetUserID(ctx context.Context) string {
	if v, ok := ctx.Value(ContextKeyUserID).(string); ok {
		return v
	}
	return ""
}

func GetTenantID(ctx context.Context) string {
	if v, ok := ctx.Value(ContextKeyTenantID).(string); ok {
		return v
	}
	return ""
}

func GetBuyerID(ctx context.Context) string {
	if v, ok := ctx.Value(ContextKeyBuyerID).(string); ok {
		return v
	}
	return ""
}

func GetAdminID(ctx context.Context) string {
	if v, ok := ctx.Value(ContextKeyAdminID).(string); ok {
		return v
	}
	return ""
}

func GetScope(ctx context.Context) string {
	if v, ok := ctx.Value(ContextKeyScope).(string); ok {
		return v
	}
	return ""
}
