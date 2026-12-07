package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

const testSecret = "test-secret-with-at-least-32-bytes-long"

func TestConfiguration(t *testing.T) {
	for _, tt := range []struct{ name, secret, manager, managerPassword, viewer, viewerPassword string }{
		{"short key", "short", "manager", "pass", "viewer", "pass"},
		{"empty manager", testSecret, "", "pass", "viewer", "pass"},
		{"empty viewer", testSecret, "manager", "pass", "", "pass"},
		{"duplicate users", testSecret, "same", "pass", "same", "pass"},
		{"empty manager password", testSecret, "manager", "", "viewer", "pass"},
		{"empty viewer password", testSecret, "manager", "pass", "viewer", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := New(tt.secret, tt.manager, tt.managerPassword, tt.viewer, tt.viewerPassword)
			require.Error(t, err)
		})
	}
}

func TestLogin(t *testing.T) {
	s, err := New(testSecret, "manager", "manager-password", "viewer", "viewer-password")
	require.NoError(t, err)
	for _, tt := range []struct {
		username, password, role string
		valid                    bool
	}{
		{"manager", "manager-password", RoleManager, true},
		{"viewer", "viewer-password", RoleViewer, true},
		{"manager", "bad", "", false},
		{"unknown", "manager-password", "", false},
		{"", "", "", false},
	} {
		t.Run(tt.username+tt.password, func(t *testing.T) {
			response, err := s.Login(tt.username, tt.password)
			if !tt.valid {
				require.ErrorIs(t, err, ErrInvalidCredentials)
				return
			}
			require.NoError(t, err)
			require.Equal(t, "Bearer", response.TokenType)
			require.Equal(t, int64(3600), response.ExpiresIn)
			require.Len(t, strings.Split(response.AccessToken, "."), 3)
			claims, err := s.Verify(response.AccessToken)
			require.NoError(t, err)
			require.Equal(t, tt.username, claims.Subject)
			require.Equal(t, tt.role, claims.Role)
			require.WithinDuration(t, time.Now().Add(time.Hour), claims.ExpiresAt.Time, 2*time.Second)
		})
	}
}

func TestVerifyRejectsInvalidTokens(t *testing.T) {
	s, err := New(testSecret, "manager", "password", "viewer", "password")
	require.NoError(t, err)
	for _, tt := range []struct {
		name   string
		modify func(jwt.MapClaims)
		method jwt.SigningMethod
		key    any
	}{
		{"expired", func(c jwt.MapClaims) { c["exp"] = time.Now().Add(-time.Hour).Unix() }, jwt.SigningMethodHS256, []byte(testSecret)},
		{"missing expiry", func(c jwt.MapClaims) { delete(c, "exp") }, jwt.SigningMethodHS256, []byte(testSecret)},
		{"missing issued at", func(c jwt.MapClaims) { delete(c, "iat") }, jwt.SigningMethodHS256, []byte(testSecret)},
		{"future issued at", func(c jwt.MapClaims) { c["iat"] = time.Now().Add(time.Hour).Unix() }, jwt.SigningMethodHS256, []byte(testSecret)},
		{"future not before", func(c jwt.MapClaims) { c["nbf"] = time.Now().Add(time.Hour).Unix() }, jwt.SigningMethodHS256, []byte(testSecret)},
		{"wrong issuer", func(c jwt.MapClaims) { c["iss"] = "other" }, jwt.SigningMethodHS256, []byte(testSecret)},
		{"wrong audience", func(c jwt.MapClaims) { c["aud"] = "other" }, jwt.SigningMethodHS256, []byte(testSecret)},
		{"missing subject", func(c jwt.MapClaims) { delete(c, "sub") }, jwt.SigningMethodHS256, []byte(testSecret)},
		{"unknown role", func(c jwt.MapClaims) { c["role"] = "root" }, jwt.SigningMethodHS256, []byte(testSecret)},
		{"wrong key", func(c jwt.MapClaims) {}, jwt.SigningMethodHS256, []byte("another-signing-key-longer-than-32-bytes")},
		{"wrong algorithm", func(c jwt.MapClaims) {}, jwt.SigningMethodHS384, []byte(testSecret)},
		{"unsigned", func(c jwt.MapClaims) {}, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType},
	} {
		t.Run(tt.name, func(t *testing.T) {
			claims := jwt.MapClaims{"sub": "manager", "role": RoleManager, "iss": issuer, "aud": audience, "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix()}
			tt.modify(claims)
			raw, err := jwt.NewWithClaims(tt.method, claims).SignedString(tt.key)
			require.NoError(t, err)
			_, err = s.Verify(raw)
			require.Error(t, err)
		})
	}
	for _, raw := range []string{"", "bad", "a.b.c"} {
		_, err = s.Verify(raw)
		require.Error(t, err)
	}
}
