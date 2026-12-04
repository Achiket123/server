package models

import (
	"math/rand/v2"
	"sync"
	"time"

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
	Title           string
	Content         string
	History         []StoredOp
	DocumentVersion int
	UpdatedAt       time.Time
	Clients         map[int]*Client
}

type Document struct {
	gorm.Model
	Title       string    `json:"title" gorm:"type:text;not null;default:'Untitled'"`
	Content     string    `json:"content" gorm:"type:text;not null;default:''"`
	Version     int       `json:"version" gorm:"not null;default:0"`
	CreatedByID uint      `json:"created_by_id" gorm:"index;not null"`
	CreatedBy   UserModel `json:"-" gorm:"foreignKey:CreatedByID;constraint:OnDelete:CASCADE"`
}

func CreateDocument(UserID int) *DocumentModel {
	return &DocumentModel{
		UserID:    UserID,
		ID:        rand.IntN(10000000),
		Title:     "Untitled",
		Content:   "",
		UpdatedAt: time.Now(),
		Clients:   make(map[int]*Client),
	}
}

func NewDocumentModel(id, userID int, title, content string, version int, history []StoredOp, updatedAt time.Time) *DocumentModel {
	if title == "" {
		title = "Untitled"
	}
	return &DocumentModel{
		UserID:          userID,
		ID:              id,
		Title:           title,
		Content:         content,
		DocumentVersion: version,
		History:         history,
		UpdatedAt:       updatedAt,
		Clients:         make(map[int]*Client),
	}
}
