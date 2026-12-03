package auth

import (
	"encoding/base64"
	"net/http"
	"ot/db"
	"ot/models"
	"ot/utils"

	"github.com/gin-gonic/gin"
)

type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func LoginHandler(c *gin.Context) {
	// body will contain base64 url encoded email and password
	body := LoginRequest{}
	if err := c.ShouldBindBodyWithJSON(&body); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err})
		return
	}
	emailBytes, err := base64.RawURLEncoding.DecodeString(body.Email)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err})
		return
	}
	passwordBytes, err := base64.RawURLEncoding.DecodeString(body.Password)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err})
		return
	}
	email, password := string(emailBytes), string(passwordBytes)
	passwordHash := utils.GenerateHash(password)

	user := models.UserModel{}
	if err := db.DB.Find("email=?", email).First(&user).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err})
		return
	}
	if string(passwordHash) != user.Password {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Invalid Email and Password"})
		return
	}

	userAccessToken := utils.GenerateAccessToken(user)
	userRefreshToken := utils.GenerateRefreshToken(user)
	c.Header("access_token", string(userAccessToken))
	c.Header("refresh_token", string(userRefreshToken))
	c.JSON(http.StatusAccepted, gin.H{"Status": "Accepted"})

}
