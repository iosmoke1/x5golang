package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"example.com/order-service/internal/auth"
	"example.com/order-service/internal/repository/memory"
	"example.com/order-service/internal/service"
	"github.com/stretchr/testify/require"
)

func TestLoginAndRoles(t *testing.T) {
	h := NewRouter(service.NewOrderService(memory.NewOrderRepository()), quietLogger(), testAuthenticator())
	for _, path := range []string{"/health", "/swagger/index.html"} {
		require.Equal(t, 200, requestWithAuthorization(h, "GET", path, "", "").Code)
	}
	for _, header := range []string{"", "Basic abc", "Bearer", "Bearer bad", "Bearer a b"} {
		response := requestWithAuthorization(h, "GET", "/api/v1/orders", "", header)
		require.Equal(t, 401, response.Code)
		require.NotEmpty(t, response.Header().Get("WWW-Authenticate"))
	}
	for _, tt := range []struct {
		body   string
		status int
	}{
		{"{", 400},
		{`{"username":"manager","password":"bad"}`, 401},
		{`{"username":"unknown","password":"manager-password"}`, 401},
		{`{}`, 401},
		{`{"username":"manager","password":"manager-password"}`, 200},
		{`{"username":"viewer","password":"viewer-password"}`, 200},
	} {
		response := requestWithAuthorization(h, "POST", "/api/v1/auth/token", tt.body, "")
		require.Equal(t, tt.status, response.Code)
		if tt.status == 200 {
			require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
			var token auth.TokenResponse
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &token))
			require.Equal(t, 200, requestWithAuthorization(h, "GET", "/api/v1/orders", "", "Bearer "+token.AccessToken).Code)
			write := requestWithAuthorization(h, "POST", "/api/v1/orders", `{"items":[{"name":"A","price":1,"quantity":1}]}`, "Bearer "+token.AccessToken)
			want := 201
			if tt.body == `{"username":"viewer","password":"viewer-password"}` {
				want = 403
			}
			require.Equal(t, want, write.Code)
		}
	}
	viewer, err := testAuthenticator().Login("viewer", "viewer-password")
	require.NoError(t, err)
	for _, path := range []string{"/api/v1/orders/1", "/api/v1/orders/1/history"} {
		require.Equal(t, 200, requestWithAuthorization(h, "GET", path, "", "Bearer "+viewer.AccessToken).Code)
	}
	response := requestWithAuthorization(h, "PATCH", "/api/v1/orders/1/status", `{"status":"processing"}`, "Bearer "+viewer.AccessToken)
	require.Equal(t, 403, response.Code)
	response = requestWithAuthorization(h, "PATCH", "/api/v1/orders/1/status", `{"status":"processing"}`, "")
	require.Equal(t, 401, response.Code)
	rec := httptest.NewRecorder()
	managerMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("must not call next without claims") })).ServeHTTP(rec, httptest.NewRequest("POST", "/", nil))
	require.Equal(t, 403, rec.Code)
}
