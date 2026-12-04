package auth

import (
	"errors"
	"net/http"
	"net/mail"
	"ot/db"
	"ot/models"
	"ot/utils"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type RegisterRequest struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type RefreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

type LogoutRequest struct {
	RefreshToken string `json:"refresh_token"`
}

type UserResponse struct {
	ID    uint   `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type AuthResponse struct {
	AccessToken  string       `json:"access_token"`
	RefreshToken string       `json:"refresh_token"`
	User         UserResponse `json:"user"`
}

func toUserResponse(user models.UserModel) UserResponse {
	return UserResponse{
		ID:    user.ID,
		Name:  user.Name,
		Email: user.Email,
	}
}

func normalizeEmail(raw string) string {
	return strings.TrimSpace(strings.ToLower(raw))
}

func isValidEmail(email string) bool {
	if email == "" || len(email) > 254 {
		return false
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		return false
	}
	at := strings.LastIndex(email, "@")
	return at > 0 && strings.Contains(email[at+1:], ".")
}

func issueTokenPair(tx *gorm.DB, user models.UserModel) (AuthResponse, error) {
	accessToken, err := utils.GenerateAccessToken(user)
	if err != nil {
		return AuthResponse{}, err
	}
	refreshToken, expiresAt, err := utils.GenerateRefreshToken(user)
	if err != nil {
		return AuthResponse{}, err
	}

	record := models.RefreshToken{
		UserID:    user.ID,
		TokenHash: utils.HashToken(refreshToken),
		ExpiresAt: expiresAt,
		Revoked:   false,
	}
	if err := tx.Create(&record).Error; err != nil {
		return AuthResponse{}, err
	}

	return AuthResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		User:         toUserResponse(user),
	}, nil
}

// RegisterHandler creates a new user account and returns access/refresh tokens.
func RegisterHandler(c *gin.Context) {
	var body RegisterRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	name := strings.TrimSpace(body.Name)
	email := normalizeEmail(body.Email)
	password := body.Password

	if name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "name is required"})
		return
	}
	if !isValidEmail(email) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "valid email is required"})
		return
	}
	if len(password) < 6 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "password must be at least 6 characters"})
		return
	}
	if len(password) > 72 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "password must be at most 72 characters"})
		return
	}

	var existing models.UserModel
	err := db.DB.Where("email = ?", email).First(&existing).Error
	if err == nil {
		c.JSON(http.StatusConflict, gin.H{"error": "email is already registered"})
		return
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to check existing user"})
		return
	}

	passwordHash, err := utils.GenerateHash(password)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to hash password"})
		return
	}

	user := models.UserModel{
		Name:     name,
		Email:    email,
		Password: string(passwordHash),
	}

	var authResp AuthResponse
	err = db.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&user).Error; err != nil {
			return err
		}
		resp, err := issueTokenPair(tx, user)
		if err != nil {
			return err
		}
		authResp = resp
		return nil
	})
	if err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) || strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			c.JSON(http.StatusConflict, gin.H{"error": "email is already registered"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create user", "message": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, authResp)
}

// LoginHandler authenticates a user with plain JSON email/password and returns tokens.
func LoginHandler(c *gin.Context) {
	var body LoginRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	email := normalizeEmail(body.Email)
	if email == "" || body.Password == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "email and password are required"})
		return
	}

	var user models.UserModel
	if err := db.DB.Where("email = ?", email).First(&user).Error; err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid email or password"})
		return
	}

	if !utils.VerifyPassword(user.Password, body.Password) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid email or password"})
		return
	}

	authResp, err := issueTokenPair(db.DB, user)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "could not issue authentication tokens"})
		return
	}

	c.JSON(http.StatusOK, authResp)
}

// RefreshHandler validates and rotates a refresh token, rejecting reused or revoked tokens.
func RefreshHandler(c *gin.Context) {
	var body RefreshRequest
	if err := c.ShouldBindJSON(&body); err != nil || strings.TrimSpace(body.RefreshToken) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "refresh_token is required"})
		return
	}

	if _, err := utils.ParseToken(body.RefreshToken, utils.TokenTypeRefresh); err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired refresh token"})
		return
	}

	tokenHash := utils.HashToken(body.RefreshToken)
	var authResp AuthResponse
	var errUnauthorized = errors.New("unauthorized")

	err := db.DB.Transaction(func(tx *gorm.DB) error {
		var stored models.RefreshToken
		if err := tx.Where("token_hash = ?", tokenHash).First(&stored).Error; err != nil {
			return errUnauthorized
		}

		if stored.Revoked {
			// Refresh token reuse detected: revoke all active tokens for this user.
			tx.Model(&models.RefreshToken{}).
				Where("user_id = ? AND revoked = ?", stored.UserID, false).
				Update("revoked", true)
			return errUnauthorized
		}

		if time.Now().After(stored.ExpiresAt) {
			return errUnauthorized
		}

		res := tx.Model(&models.RefreshToken{}).
			Where("id = ? AND revoked = ?", stored.ID, false).
			Update("revoked", true)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errUnauthorized
		}

		var user models.UserModel
		if err := tx.Where("id = ?", stored.UserID).First(&user).Error; err != nil {
			return errUnauthorized
		}

		resp, err := issueTokenPair(tx, user)
		if err != nil {
			return err
		}
		authResp = resp
		return nil
	})
	if err != nil {
		if errors.Is(err, errUnauthorized) {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid or revoked refresh token"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to refresh token"})
		return
	}

	c.JSON(http.StatusOK, authResp)
}

// LogoutHandler revokes the provided refresh token.
func LogoutHandler(c *gin.Context) {
	var body LogoutRequest
	if err := c.ShouldBindJSON(&body); err != nil || strings.TrimSpace(body.RefreshToken) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "refresh_token is required"})
		return
	}

	tokenHash := utils.HashToken(body.RefreshToken)
	if err := db.DB.Model(&models.RefreshToken{}).
		Where("token_hash = ?", tokenHash).
		Update("revoked", true).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to revoke refresh token"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "logged out"})
}
