package handler

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSwagger(t *testing.T) {
	h := NewRouter(failingService{}, quietLogger(), testAuthenticator())
	ui := requestWithAuthorization(h, "GET", "/swagger/index.html", "", "")
	require.Equal(t, 200, ui.Code)
	require.Contains(t, ui.Header().Get("Content-Type"), "text/html")
	require.Contains(t, ui.Body.String(), "Swagger UI")
	spec := requestWithAuthorization(h, "GET", "/swagger/doc.json", "", "")
	require.Equal(t, 200, spec.Code)
	var document struct {
		Swagger string                     `json:"swagger"`
		Paths   map[string]json.RawMessage `json:"paths"`
	}
	require.NoError(t, json.Unmarshal(spec.Body.Bytes(), &document))
	require.Equal(t, "2.0", document.Swagger)
	for _, path := range []string{"/health", "/api/v1/auth/token", "/api/v1/orders", "/api/v1/orders/{id}", "/api/v1/orders/{id}/status", "/api/v1/orders/{id}/history"} {
		require.Contains(t, document.Paths, path)
	}
}
