package models

import (
	"math/rand/v2"
	"sync"

	"github.com/gorilla/websocket"
	"gorm.io/gorm"
)

type Client struct {
	sync.Mutex
	Conn *websocket.Conn
	Name string
}

type DocumentModel struct {
	sync.RWMutex
	UserID          int
	ID              int
	Content         string
	History         []StoredOp
	DocumentVersion int
	Clients         map[int]*Client
}

type Document struct {
	gorm.Model
	CreatedByID int `json:"created_by_id" gorm:"created_by_id"`
	CreatedBy   UserModel	`json:"user_model" gorm:"created_by;reference:UserModel"`
	
}

func CreateDocument(UserID int) *DocumentModel {
	return &DocumentModel{
		UserID:  UserID,
		ID:      rand.IntN(10000000),
		Content: "",
		Clients: make(map[int]*Client),
	}

}
