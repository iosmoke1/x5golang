package handler

import (
	"context"
	"encoding/json"
	"example.com/order-service/internal/auth"
	"example.com/order-service/internal/order"
	"example.com/order-service/internal/repository/memory"
	"example.com/order-service/internal/repository/postgres"
	"example.com/order-service/internal/service"
	"example.com/order-service/testutil"
	"github.com/stretchr/testify/require"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func request(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	token, err := testAuthenticator().Login("manager", "manager-password")
	if err != nil {
		panic(err)
	}
	return requestWithAuthorization(h, method, path, body, "Bearer "+token.AccessToken)
}

func testAuthenticator() *auth.Service {
	service, err := auth.New("test-secret-with-at-least-32-bytes-long", "manager", "manager-password", "viewer", "viewer-password")
	if err != nil {
		panic(err)
	}
	return service
}

func requestWithAuthorization(h http.Handler, method, path, body, authorization string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	h.ServeHTTP(rec, req)
	return rec
}
func quietLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestAPI(t *testing.T) { checkAPI(t, service.NewOrderService(memory.NewOrderRepository())) }
func TestPostgresAPI(t *testing.T) {
	dsn := testutil.Database(t)
	repo, err := postgres.Open(context.Background(), dsn)
	require.NoError(t, err)
	defer repo.Close()
	checkAPI(t, service.NewOrderService(repo))
}
func checkAPI(t *testing.T, s OrderService) {
	h := NewRouter(s, quietLogger(), testAuthenticator())
	require.JSONEq(t, `{"status":"ok"}`, request(h, "GET", "/health", "").Body.String())
	list := request(h, "GET", "/api/v1/orders", "")
	require.Equal(t, 200, list.Code)
	require.JSONEq(t, "[]", list.Body.String())
	rec := request(h, "POST", "/api/v1/orders", `{"items":[{"name":"Keyboard","quantity":2,"price":500}]}`)
	require.Equal(t, 201, rec.Code)
	require.NotEmpty(t, rec.Header().Get("X-Request-ID"))
	var value order.Order
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &value))
	require.Equal(t, int64(1000), value.TotalPrice)
	require.Equal(t, order.StatusNew, value.Status)
	id := value.ID
	path := fmtPath(id)
	for _, url := range []string{path, "/api/v1/orders", path + "/history"} {
		require.Equal(t, 200, request(h, "GET", url, "").Code)
	}
	for _, status := range []string{"processing", "completed"} {
		rec = request(h, "PATCH", path+"/status", `{"status":"`+status+`"}`)
		require.Equal(t, 200, rec.Code)
	}
	var history []order.StatusChange
	require.NoError(t, json.Unmarshal(request(h, "GET", path+"/history", "").Body.Bytes(), &history))
	require.Len(t, history, 3)
	for i, v := range history {
		if i > 0 {
			require.False(t, v.ChangedAt.Before(history[i-1].ChangedAt))
		}
	}
	for _, tt := range []struct {
		method, url, body, code string
		status                  int
	}{
		{"POST", "/api/v1/orders", "{", "INVALID_JSON", 400},
		{"POST", "/api/v1/orders", "{} {}", "INVALID_JSON", 400},
		{"POST", "/api/v1/orders", "{} trailing", "INVALID_JSON", 400},
		{"POST", "/api/v1/orders", "null", "VALIDATION_ERROR", 400},
		{"POST", "/api/v1/orders", `{"items":[]}`, "VALIDATION_ERROR", 400},
		{"POST", "/api/v1/orders", `{"items":[{"name":"","price":1,"quantity":1}]}`, "VALIDATION_ERROR", 400},
		{"POST", "/api/v1/orders", `{"items":[{"name":"A","price":0,"quantity":1}]}`, "VALIDATION_ERROR", 400},
		{"GET", "/api/v1/orders/abc", "", "VALIDATION_ERROR", 400},
		{"GET", "/api/v1/orders/0", "", "VALIDATION_ERROR", 400},
		{"GET", "/api/v1/orders/999999", "", "ORDER_NOT_FOUND", 404},
		{"GET", "/api/v1/orders/999999/history", "", "ORDER_NOT_FOUND", 404},
		{"GET", "/api/v1/orders/abc/history", "", "VALIDATION_ERROR", 400},
		{"PATCH", "/api/v1/orders/abc/status", `{}`, "VALIDATION_ERROR", 400},
		{"PATCH", path + "/status", "{", "INVALID_JSON", 400},
		{"PATCH", path + "/status", `{"status":"bad"}`, "INVALID_STATUS", 400},
		{"PATCH", path + "/status", `{"status":"processing"}`, "INVALID_STATUS_TRANSITION", 409},
		{"PATCH", "/api/v1/orders/999999/status", `{"status":"processing"}`, "ORDER_NOT_FOUND", 404},
	} {
		t.Run(tt.method+tt.url+tt.body, func(t *testing.T) {
			rec := request(h, tt.method, tt.url, tt.body)
			require.Equal(t, tt.status, rec.Code)
			require.Contains(t, rec.Header().Get("Content-Type"), "application/json")
			var body errorResponse
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			require.Equal(t, tt.code, body.Code)
		})
	}
	require.Equal(t, 200, request(h, "GET", "/health", "").Code)
	require.Equal(t, 200, request(h, "GET", "/swagger/index.html", "").Code)
}

func fmtPath(id int64) string { return "/api/v1/orders/" + strconv.FormatInt(id, 10) }
