package models

import (
	"math/rand/v2"
	"sync"

	"github.com/gorilla/websocket"
)

type Client struct {
	sync.Mutex
	Conn *websocket.Conn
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

func CreateDocument(UserID int) *DocumentModel {
	return &DocumentModel{
		UserID:  UserID,
		ID:      rand.IntN(10000000),
		Content: "",
		Clients: make(map[int]*Client),
	}

}
