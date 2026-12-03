package auth

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"ot/models"
	"ot/utils"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func TestAuthMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("JWT_SECRET", "middleware-secret")

	user := models.UserModel{
		Model: gorm.Model{ID: 7},
		Name:  "Bob",
		Email: "bob@example.com",
	}
	access, err := utils.GenerateAccessToken(user)
	if err != nil {
		t.Fatalf("GenerateAccessToken: %v", err)
	}
	refresh, _, err := utils.GenerateRefreshToken(user)
	if err != nil {
		t.Fatalf("GenerateRefreshToken: %v", err)
	}

	r := gin.New()
	r.GET("/protected", AuthMiddleware(), func(c *gin.Context) {
		uid, _ := c.Get(ContextUserIDKey)
		name, _ := c.Get(ContextUserNameKey)
		c.JSON(http.StatusOK, gin.H{"user_id": uid, "name": name})
	})
	r.GET("/ws", WSAuthMiddleware(), func(c *gin.Context) {
		uid, _ := c.Get(ContextUserIDKey)
		name, _ := c.Get(ContextUserNameKey)
		c.JSON(http.StatusOK, gin.H{"user_id": uid, "name": name})
	})

	// Missing Authorization header
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}

	// Refresh token rejected on protected route
	req = httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set("Authorization", "Bearer "+refresh)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for refresh token, got %d", w.Code)
	}

	// Query token NOT accepted on regular AuthMiddleware
	req = httptest.NewRequest(http.MethodGet, "/protected?token="+access, nil)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when passing query token to AuthMiddleware, got %d", w.Code)
	}

	// Valid Bearer header accepted
	req = httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set("Authorization", "Bearer "+access)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// WSAuthMiddleware accepts ?token=
	req = httptest.NewRequest(http.MethodGet, "/ws?token="+access, nil)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on /ws?token=, got %d: %s", w.Code, w.Body.String())
	}

	// WSAuthMiddleware accepts Authorization header too
	req = httptest.NewRequest(http.MethodGet, "/ws", nil)
	req.Header.Set("Authorization", "Bearer "+access)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on /ws with header, got %d: %s", w.Code, w.Body.String())
	}
}

func TestAuthHandlersBadInputReturns400(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/auth/register", RegisterHandler)
	r.POST("/auth/login", LoginHandler)
	r.POST("/auth/refresh", RefreshHandler)
	r.POST("/auth/logout", LogoutHandler)

	cases := []struct {
		path string
		body string
	}{
		{"/auth/register", `{"name":"","email":"bad","password":"123"}`},
		{"/auth/register", `{"name":"Alice","email":"not-an-email","password":"password123"}`},
		{"/auth/register", `{"name":"Alice","email":"a@b.com","password":"123"}`},
		{"/auth/login", `{}`},
		{"/auth/login", `invalid-json`},
		{"/auth/refresh", `{}`},
		{"/auth/logout", `{}`},
	}

	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodPost, tc.path, bytes.NewBufferString(tc.body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s with %s: expected 400, got %d (%s)", tc.path, tc.body, w.Code, w.Body.String())
		}
	}
}
