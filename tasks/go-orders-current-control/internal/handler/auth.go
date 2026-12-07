package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"example.com/order-service/internal/auth"
)

type LoginInput struct {
	Username string `json:"username" example:"manager"`
	Password string `json:"password" example:"local-manager-password"`
}

type claimsKey struct{}

// @Summary Получить JWT
// @Description Учётные данные задаются через окружение. Токен действует один час. Роли manager и viewer.
// @Tags auth
// @Accept json
// @Produce json
// @Param request body LoginInput true "Логин и пароль"
// @Success 200 {object} auth.TokenResponse
// @Failure 400 {object} errorResponse
// @Failure 401 {object} errorResponse
// @Failure 500 {object} errorResponse
// @Router /api/v1/auth/token [post]
func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	var input LoginInput
	if !decodeBody(w, r, &input) {
		return
	}
	response, err := h.auth.Login(input.Username, input.Password)
	if errors.Is(err, auth.ErrInvalidCredentials) {
		writeJSON(w, http.StatusUnauthorized, errorResponse{"invalid username or password", "INVALID_CREDENTIALS"})
		return
	}
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, response)
}

func (h *Handler) authenticateMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fields := strings.Fields(r.Header.Get("Authorization"))
		if len(fields) != 2 || !strings.EqualFold(fields[0], "Bearer") {
			unauthorized(w)
			return
		}
		claims, err := h.auth.Verify(fields[1])
		if err != nil {
			unauthorized(w)
			return
		}
		ctx := context.WithValue(r.Context(), claimsKey{}, claims)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func managerMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := r.Context().Value(claimsKey{}).(auth.Claims)
		if !ok || claims.Role != auth.RoleManager {
			writeJSON(w, http.StatusForbidden, errorResponse{"manager role is required", "FORBIDDEN"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="orders"`)
	writeJSON(w, http.StatusUnauthorized, errorResponse{"valid bearer token is required", "UNAUTHORIZED"})
}
