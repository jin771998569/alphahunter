package service

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/config"
	"alphahunter/model"
)

// setupAuthTestDB creates an in-memory SQLite DB with the user table
// migrated. Each call returns a fresh DB so tests are independent.
func setupAuthTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.User{}); err != nil {
		t.Fatalf("automigrate user: %v", err)
	}
	return db
}

// testJWTConfig returns a config with a known signing key + 1h expiry.
func testJWTConfig() config.JWT {
	return config.JWT{
		SigningKey:  "test-signing-key-do-not-use-in-prod",
		ExpiresTime: 3600,
		Issuer:      "test",
	}
}

func TestAuthSignup_Basic(t *testing.T) {
	db := setupAuthTestDB(t)
	svc := NewAuthService(db, testJWTConfig())
	ctx := context.Background()

	result, err := svc.Signup(ctx, SignupRequest{
		Username: "alice",
		Email:    "alice@example.com",
		Password: "secret123",
	})
	if err != nil {
		t.Fatalf("Signup: %v", err)
	}
	if result.UserID == 0 {
		t.Error("expected non-zero user_id")
	}
	if result.Token == "" {
		t.Error("expected non-empty token")
	}

	// Verify the user is in DB with bcrypt hash
	var u model.User
	if err := db.First(&u, result.UserID).Error; err != nil {
		t.Fatalf("user not in db: %v", err)
	}
	if u.Username != "alice" {
		t.Errorf("username = %q, want %q", u.Username, "alice")
	}
	if u.PasswordHash == "secret123" {
		t.Error("password stored in plaintext (should be bcrypt hashed)")
	}
	if !strings.HasPrefix(u.PasswordHash, "$2a$") && !strings.HasPrefix(u.PasswordHash, "$2b$") {
		t.Errorf("password hash doesn't look like bcrypt: %q", u.PasswordHash[:10])
	}
}

func TestAuthSignup_DuplicateUsername(t *testing.T) {
	db := setupAuthTestDB(t)
	svc := NewAuthService(db, testJWTConfig())
	ctx := context.Background()

	if _, err := svc.Signup(ctx, SignupRequest{Username: "bob", Password: "secret123"}); err != nil {
		t.Fatalf("first Signup: %v", err)
	}
	_, err := svc.Signup(ctx, SignupRequest{Username: "bob", Password: "different123"})
	if err == nil {
		t.Fatal("expected error on duplicate username")
	}
	if !IsConflict(err) {
		t.Errorf("expected ErrConflict, got %v", err)
	}
}

func TestAuthSignup_WeakPassword(t *testing.T) {
	db := setupAuthTestDB(t)
	svc := NewAuthService(db, testJWTConfig())
	ctx := context.Background()

	_, err := svc.Signup(ctx, SignupRequest{Username: "carol", Password: "short"})
	if err == nil {
		t.Fatal("expected error on short password")
	}
	if !IsBadRequest(err) {
		t.Errorf("expected ErrBadRequest, got %v", err)
	}
}

func TestAuthSignup_InvalidUsername(t *testing.T) {
	db := setupAuthTestDB(t)
	svc := NewAuthService(db, testJWTConfig())
	ctx := context.Background()

	cases := []string{
		"",          // empty
		"ab",        // too short
		"a@b",       // invalid char
		"hello world", // space
		strings.Repeat("a", 33), // too long
	}
	for _, name := range cases {
		_, err := svc.Signup(ctx, SignupRequest{Username: name, Password: "secret123"})
		if err == nil {
			t.Errorf("expected error for username %q, got nil", name)
		}
		if !IsBadRequest(err) {
			t.Errorf("expected ErrBadRequest for %q, got %v", name, err)
		}
	}
}

func TestAuthLogin_Success(t *testing.T) {
	db := setupAuthTestDB(t)
	svc := NewAuthService(db, testJWTConfig())
	ctx := context.Background()

	if _, err := svc.Signup(ctx, SignupRequest{Username: "dave", Password: "secret123"}); err != nil {
		t.Fatalf("Signup: %v", err)
	}

	token, uid, err := svc.Login(ctx, "dave", "secret123")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if token == "" {
		t.Error("expected non-empty token")
	}
	if uid == 0 {
		t.Error("expected non-zero user_id")
	}

	// Verify token decodes back to the same user
	gotUID, err := svc.VerifyToken(token)
	if err != nil {
		t.Fatalf("VerifyToken: %v", err)
	}
	if gotUID != uid {
		t.Errorf("VerifyToken uid = %d, want %d", gotUID, uid)
	}
}

func TestAuthLogin_BadCredentials(t *testing.T) {
	db := setupAuthTestDB(t)
	svc := NewAuthService(db, testJWTConfig())
	ctx := context.Background()

	if _, err := svc.Signup(ctx, SignupRequest{Username: "eve", Password: "secret123"}); err != nil {
		t.Fatalf("Signup: %v", err)
	}

	// Wrong password
	_, _, err := svc.Login(ctx, "eve", "wrongpass")
	if err == nil {
		t.Fatal("expected error on wrong password")
	}
	if !IsUnauthorized(err) {
		t.Errorf("expected ErrUnauthorized, got %v", err)
	}

	// Nonexistent user
	_, _, err = svc.Login(ctx, "nobody", "secret123")
	if !IsUnauthorized(err) {
		t.Errorf("expected ErrUnauthorized for unknown user, got %v", err)
	}
}

func TestAuthLogin_InactiveUser(t *testing.T) {
	db := setupAuthTestDB(t)
	svc := NewAuthService(db, testJWTConfig())
	ctx := context.Background()

	// Create a user, then mark inactive directly in DB
	if _, err := svc.Signup(ctx, SignupRequest{Username: "frank", Password: "secret123"}); err != nil {
		t.Fatalf("Signup: %v", err)
	}
	if err := db.Model(&model.User{}).Where("username = ?", "frank").Update("is_active", 0).Error; err != nil {
		t.Fatalf("deactivate: %v", err)
	}

	_, _, err := svc.Login(ctx, "frank", "secret123")
	if err == nil {
		t.Fatal("expected error on inactive user")
	}
	if !IsForbidden(err) {
		t.Errorf("expected ErrForbidden, got %v", err)
	}
}

func TestAuthVerifyToken_Invalid(t *testing.T) {
	db := setupAuthTestDB(t)
	svc := NewAuthService(db, testJWTConfig())

	cases := []string{
		"",
		"not-a-jwt",
		"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.invalid.signature",
	}
	for _, tok := range cases {
		if _, err := svc.VerifyToken(tok); err == nil {
			t.Errorf("expected error for token %q", tok)
		}
	}
}

func TestAuthVerifyToken_Expired(t *testing.T) {
	db := setupAuthTestDB(t)
	svc := NewAuthService(db, testJWTConfig())

	// Hand-craft a JWT with exp in the past to verify VerifyToken
	// correctly rejects expired tokens (the production issueToken
	// refuses to mint past-expiry tokens, so we can't reach this state
	// via the public API).
	now := time.Now()
	expired := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"user_id": 1,
		"iat":     now.Add(-2 * time.Hour).Unix(),
		"exp":     now.Add(-1 * time.Hour).Unix(),
	})
	tok, err := expired.SignedString([]byte(testJWTConfig().SigningKey))
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if _, err := svc.VerifyToken(tok); err == nil {
		t.Error("expected error for expired token")
	}
}

func TestAuthGetUser(t *testing.T) {
	db := setupAuthTestDB(t)
	svc := NewAuthService(db, testJWTConfig())
	ctx := context.Background()

	res, err := svc.Signup(ctx, SignupRequest{Username: "henry", Password: "secret123"})
	if err != nil {
		t.Fatalf("Signup: %v", err)
	}
	user, err := svc.GetUser(ctx, res.UserID)
	if err != nil {
		t.Fatalf("GetUser: %v", err)
	}
	if user.Username != "henry" {
		t.Errorf("username = %q, want %q", user.Username, "henry")
	}
}

// smoke test: tests can run with a temporary HOME for env-var override
func TestMain(m *testing.M) {
	os.Exit(m.Run())
}
