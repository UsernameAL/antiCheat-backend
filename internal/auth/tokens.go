package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"time"

	"github.com/UsernameAL/antiCheat-backend/internal/httpx"
	"github.com/golang-jwt/jwt/v5"
)

type TokenManager struct {
	issuer    string
	secret    []byte
	accessTTL time.Duration
}

type Claims struct {
	UserID        string   `json:"uid"`
	InstitutionID string   `json:"iid"`
	Email         string   `json:"email"`
	Roles         []string `json:"roles"`
	jwt.RegisteredClaims
}

func NewTokenManager(issuer, secret string, accessTTL time.Duration) TokenManager {
	return TokenManager{issuer: issuer, secret: []byte(secret), accessTTL: accessTTL}
}

func (tm TokenManager) IssueAccessToken(principal httpx.Principal) (string, int, error) {
	now := time.Now().UTC()
	expires := now.Add(tm.accessTTL)
	claims := Claims{
		UserID:        principal.UserID,
		InstitutionID: principal.InstitutionID,
		Email:         principal.Email,
		Roles:         principal.Roles,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    tm.issuer,
			Subject:   principal.UserID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expires),
		},
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(tm.secret)
	return token, int(tm.accessTTL.Seconds()), err
}

func (tm TokenManager) VerifyAccessToken(token string) (httpx.Principal, error) {
	parsed, err := jwt.ParseWithClaims(token, &Claims{}, func(token *jwt.Token) (any, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, errors.New("unexpected signing method")
		}
		return tm.secret, nil
	})
	if err != nil {
		return httpx.Principal{}, err
	}
	claims, ok := parsed.Claims.(*Claims)
	if !ok || !parsed.Valid {
		return httpx.Principal{}, errors.New("invalid token")
	}
	return httpx.Principal{
		UserID:        claims.UserID,
		InstitutionID: claims.InstitutionID,
		Email:         claims.Email,
		Roles:         claims.Roles,
	}, nil
}

func NewRefreshToken() (plain string, hash string, err error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", err
	}
	plain = base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256([]byte(plain))
	hash = base64.RawURLEncoding.EncodeToString(sum[:])
	return plain, hash, nil
}

func HashOpaqueToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
