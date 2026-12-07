package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	RoleManager   = "manager"
	RoleViewer    = "viewer"
	issuer        = "orders-api"
	audience      = "orders-clients"
	tokenLifetime = time.Hour
)

var ErrInvalidCredentials = errors.New("invalid credentials")

type account struct {
	username string
	password [32]byte
	role     string
}

type Service struct {
	secret   []byte
	accounts []account
}

type Claims struct {
	Role string `json:"role"`
	jwt.RegisteredClaims
}

func (c Claims) Validate() error {
	if c.Subject == "" || c.IssuedAt == nil || (c.Role != RoleManager && c.Role != RoleViewer) {
		return errors.New("invalid identity claims")
	}
	return nil
}

type TokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type" example:"Bearer"`
	ExpiresIn   int64  `json:"expires_in" example:"3600"`
}

func New(secret, managerName, managerPassword, viewerName, viewerPassword string) (*Service, error) {
	if len(secret) < 32 {
		return nil, errors.New("JWT_SECRET must contain at least 32 bytes")
	}
	if strings.TrimSpace(managerName) == "" || strings.TrimSpace(viewerName) == "" || managerName == viewerName || managerPassword == "" || viewerPassword == "" {
		return nil, errors.New("distinct AUTH_MANAGER_USER and AUTH_VIEWER_USER and both passwords are required")
	}
	return &Service{secret: []byte(secret), accounts: []account{
		{username: managerName, password: sha256.Sum256([]byte(managerPassword)), role: RoleManager},
		{username: viewerName, password: sha256.Sum256([]byte(viewerPassword)), role: RoleViewer},
	}}, nil
}

func (s *Service) Login(username, password string) (TokenResponse, error) {
	digest := sha256.Sum256([]byte(password))
	for _, user := range s.accounts {
		passwordOK := subtle.ConstantTimeCompare(user.password[:], digest[:]) == 1
		if user.username != username || !passwordOK {
			continue
		}
		now := time.Now().UTC()
		claims := Claims{Role: user.role, RegisteredClaims: jwt.RegisteredClaims{
			Subject: user.username, Issuer: issuer, Audience: jwt.ClaimStrings{audience},
			IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(tokenLifetime)),
		}}
		token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.secret)
		if err != nil {
			return TokenResponse{}, err
		}
		return TokenResponse{AccessToken: token, TokenType: "Bearer", ExpiresIn: int64(tokenLifetime.Seconds())}, nil
	}
	return TokenResponse{}, ErrInvalidCredentials
}

func (s *Service) Verify(raw string) (Claims, error) {
	var claims Claims
	_, err := jwt.ParseWithClaims(raw, &claims, func(token *jwt.Token) (any, error) { return s.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(), jwt.WithIssuedAt(), jwt.WithIssuer(issuer), jwt.WithAudience(audience))
	if err != nil {
		return Claims{}, err
	}
	return claims, nil
}
