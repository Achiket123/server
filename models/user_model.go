package models

import (
	"gorm.io/gorm"
)

type UserModel struct {
	gorm.Model
	Name     string `json:"name" gorm:"name"`
	Email    string `json:"email" gorm:"email;unique;not null;index"`
	Password string `gorm:"password"`
}
