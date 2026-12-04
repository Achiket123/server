package db

import (
	"fmt"
	"log"
	"os"
	"ot/models"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

var DB *gorm.DB

func InitDB() *gorm.DB {
	host := os.Getenv("host")
	password := os.Getenv("password")
	database := os.Getenv("database")
	user := os.Getenv("user")
	dsn := fmt.Sprintf("host=%s password=%s dbname=%s user=%s sslmode=disable TimeZone=Asia/Kolkata", host, password, database, user)
	log.Default().Println("Connecting to Database")
	db, err := gorm.Open(postgres.Open(dsn))
	if err != nil {
		panic(err)
	}
	if err := db.AutoMigrate(
		&models.UserModel{},
		&models.RefreshToken{},
		&models.Document{},
		&models.DocumentOperation{},
	); err != nil {
		panic(err)
	}
	return db
}
