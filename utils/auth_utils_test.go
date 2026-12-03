package utils

import (
	"ot/models"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"gorm.io/gorm"
)

func TestPasswordHashingAndVerify(t *testing.T) {
	hash, err := GenerateHash("supersecret123")
	if err != nil {
		t.Fatalf("GenerateHash failed: %v", err)
	}
	if len(hash) == 0 {
		t.Fatal("expected non-empty password hash")
	}
	if !VerifyPassword(string(hash), "supersecret123") {
		t.Fatal("expected VerifyPassword to return true for matching password")
	}
	if VerifyPassword(string(hash), "wrongpassword") {
		t.Fatal("expected VerifyPassword to return false for wrong password")
	}
}

func TestJWTGenerationAndParsing(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret-key-for-unit-tests")
	user := models.UserModel{
		Model: gorm.Model{ID: 42},
		Name:  "Alice",
		Email: "alice@example.com",
	}

	access, err := GenerateAccessToken(user)
	if err != nil {
		t.Fatalf("GenerateAccessToken failed: %v", err)
	}
	claims, err := ParseToken(access, TokenTypeAccess)
	if err != nil {
		t.Fatalf("ParseToken(access) failed: %v", err)
	}
	if claims.UserID != 42 || claims.Name != "Alice" || claims.Email != "alice@example.com" {
		t.Fatalf("unexpected claims: %+v", claims)
	}
	if ttl := time.Until(claims.ExpiresAt.Time); ttl < 14*time.Minute || ttl > 16*time.Minute {
		t.Fatalf("unexpected access token TTL: %v", ttl)
	}

	if _, err := ParseToken(access, TokenTypeRefresh); err == nil {
		t.Fatal("expected access token to be rejected when expecting refresh token")
	}

	refresh1, exp1, err := GenerateRefreshToken(user)
	if err != nil {
		t.Fatalf("GenerateRefreshToken failed: %v", err)
	}
	refresh2, _, err := GenerateRefreshToken(user)
	if err != nil {
		t.Fatalf("GenerateRefreshToken(2) failed: %v", err)
	}
	if refresh1 == refresh2 {
		t.Fatal("expected unique refresh tokens on consecutive generations")
	}
	if ttl := time.Until(exp1); ttl < 6*24*time.Hour || ttl > 8*24*time.Hour {
		t.Fatalf("unexpected refresh token TTL: %v", ttl)
	}

	rClaims, err := ParseToken(refresh1, TokenTypeRefresh)
	if err != nil {
		t.Fatalf("ParseToken(refresh) failed: %v", err)
	}
	if rClaims.UserID != 42 {
		t.Fatalf("unexpected refresh user id: %d", rClaims.UserID)
	}
	if _, err := ParseToken(refresh1, TokenTypeAccess); err == nil {
		t.Fatal("expected refresh token to be rejected when expecting access token")
	}

	// Expired token must fail
	expiredClaims := TokenClaims{
		UserID:    42,
		Name:      "Alice",
		TokenType: TokenTypeAccess,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Minute)),
		},
	}
	expiredTok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, expiredClaims).SignedString([]byte("test-secret-key-for-unit-tests"))
	if err != nil {
		t.Fatalf("failed to sign expired token: %v", err)
	}
	if _, err := ParseToken(expiredTok, TokenTypeAccess); err == nil {
		t.Fatal("expected expired token to fail")
	}
}

func TestJWTSecretRequired(t *testing.T) {
	t.Setenv("JWT_SECRET", "")
	if _, err := GenerateAccessToken(models.UserModel{Model: gorm.Model{ID: 1}}); err == nil {
		t.Fatal("expected error when JWT_SECRET is empty")
	}
}

func TestHashToken(t *testing.T) {
	longToken := "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIiwibmFtZSI6IkpvaG4gRG9lIiwiaWF0IjoxNTE2MjM5MDIyfQ.SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c"
	h1 := HashToken(longToken)
	h2 := HashToken(longToken)
	if h1 == "" || h1 != h2 || len(h1) != 64 {
		t.Fatalf("unexpected HashToken output: %q vs %q", h1, h2)
	}
}
