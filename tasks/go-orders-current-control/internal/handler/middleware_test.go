package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"example.com/order-service/internal/order"
	"github.com/stretchr/testify/require"
	"log/slog"
	"strings"
	"testing"
)

type failingService struct {
	err    error
	panics bool
}

func (s failingService) fail() error {
	if s.panics {
		panic("private details")
	}
	return s.err
}
func (s failingService) Create(context.Context, order.CreateOrderInput) (order.Order, error) {
	return order.Order{}, s.fail()
}
func (s failingService) GetByID(context.Context, int64) (order.Order, error) {
	return order.Order{}, s.fail()
}
func (s failingService) List(context.Context) ([]order.Order, error) { return nil, s.fail() }
func (s failingService) UpdateStatus(context.Context, int64, order.Status) (order.Order, error) {
	return order.Order{}, s.fail()
}
func (s failingService) History(context.Context, int64) ([]order.StatusChange, error) {
	return nil, s.fail()
}

func TestInternalErrors(t *testing.T) {
	for _, panics := range []bool{false, true} {
		var logs bytes.Buffer
		h := NewRouter(failingService{err: errors.New("private details"), panics: panics}, slog.New(slog.NewJSONHandler(&logs, nil)), testAuthenticator())
		for _, tt := range []struct{ method, path, body string }{
			{"GET", "/api/v1/orders", ""},
			{"GET", "/api/v1/orders/1", ""},
			{"GET", "/api/v1/orders/1/history", ""},
			{"POST", "/api/v1/orders", `{"items":[{"name":"A","price":1,"quantity":1}]}`},
			{"PATCH", "/api/v1/orders/1/status", `{"status":"processing"}`},
		} {
			logs.Reset()
			rec := request(h, tt.method, tt.path, tt.body)
			require.Equal(t, 500, rec.Code)
			require.JSONEq(t, `{"error":"internal server error","code":"INTERNAL_ERROR"}`, rec.Body.String())
			lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
			var entry map[string]any
			require.NoError(t, json.Unmarshal([]byte(lines[len(lines)-1]), &entry))
			require.Equal(t, float64(500), entry["status"])
			for _, key := range []string{"method", "path", "status", "duration", "request_id"} {
				require.Contains(t, entry, key)
			}
			require.Equal(t, rec.Header().Get("X-Request-ID"), entry["request_id"])
		}
		require.Equal(t, 200, request(h, "GET", "/health", "").Code)
	}
}
