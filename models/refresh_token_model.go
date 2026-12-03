package models

import (
	"time"

	"gorm.io/gorm"
)

// RefreshToken stores a hashed refresh token for rotation and revocation.
type RefreshToken struct {
	gorm.Model
	UserID    uint      `gorm:"index;not null"`
	User      UserModel `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE"`
	TokenHash string    `gorm:"uniqueIndex;not null"`
	ExpiresAt time.Time `gorm:"not null"`
	Revoked   bool      `gorm:"not null;default:false"`
}
