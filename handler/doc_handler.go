package handler

import (
	"errors"
	"io"
	"log"
	"net/http"
	"ot/auth"
	"ot/db"
	"ot/models"
	"ot/ot"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

type NewDocRequest struct {
	Title string `json:"title"`
}

type DocSummary struct {
	ID        int       `json:"id"`
	Title     string    `json:"title"`
	Version   int       `json:"version"`
	UpdatedAt time.Time `json:"updated_at"`
}

func NewDocHandler(c *gin.Context) {
	userIDVal, exists := c.Get(auth.ContextUserIDKey)
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	userID, ok := userIDVal.(int)
	if !ok || userID <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	var body NewDocRequest
	if c.Request.Body != nil {
		if err := c.ShouldBindJSON(&body); err != nil && !errors.Is(err, io.EOF) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
			return
		}
	}
	title := strings.TrimSpace(body.Title)
	if title == "" {
		title = "Untitled"
	}

	var doc *models.DocumentModel
	if db.DB != nil {
		dbDoc := models.Document{
			Title:       title,
			Content:     "",
			Version:     0,
			CreatedByID: uint(userID),
		}
		if err := db.DB.Create(&dbDoc).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create document"})
			return
		}
		doc = models.NewDocumentModel(int(dbDoc.ID), userID, dbDoc.Title, dbDoc.Content, dbDoc.Version, nil, dbDoc.UpdatedAt)
	} else {
		doc = models.CreateDocument(userID)
		doc.Title = title
	}
	ot.GlobalBook.Set(doc)

	c.JSON(http.StatusOK, gin.H{"id": doc.ID, "title": doc.Title})
}

func ListDocsHandler(c *gin.Context) {
	userIDVal, exists := c.Get(auth.ContextUserIDKey)
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	userID, ok := userIDVal.(int)
	if !ok || userID <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	if db.DB != nil {
		var rows []models.Document
		if err := db.DB.Where("created_by_id = ?", userID).Order("updated_at DESC, id DESC").Find(&rows).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list documents"})
			return
		}
		docs := make([]DocSummary, 0, len(rows))
		for _, row := range rows {
			title := row.Title
			if title == "" {
				title = "Untitled"
			}
			docs = append(docs, DocSummary{
				ID:        int(row.ID),
				Title:     title,
				Version:   row.Version,
				UpdatedAt: row.UpdatedAt,
			})
		}
		c.JSON(http.StatusOK, gin.H{"docs": docs})
		return
	}

	inMem := ot.GlobalBook.ListByUser(userID)
	docs := make([]DocSummary, 0, len(inMem))
	for _, d := range inMem {
		d.RLock()
		title := d.Title
		if title == "" {
			title = "Untitled"
		}
		docs = append(docs, DocSummary{
			ID:        d.ID,
			Title:     title,
			Version:   d.DocumentVersion,
			UpdatedAt: d.UpdatedAt,
		})
		d.RUnlock()
	}
	sort.Slice(docs, func(i, j int) bool {
		if !docs[i].UpdatedAt.Equal(docs[j].UpdatedAt) {
			return docs[i].UpdatedAt.After(docs[j].UpdatedAt)
		}
		return docs[i].ID > docs[j].ID
	})
	c.JSON(http.StatusOK, gin.H{"docs": docs})
}

func JoinDocHandler(c *gin.Context) {
	docID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		log.Default().Println(err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid document id"})
		return
	}

	userIDVal, exists := c.Get(auth.ContextUserIDKey)
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	userID, ok := userIDVal.(int)
	if !ok || userID <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	userName, _ := c.Get(auth.ContextUserNameKey)
	nameStr, _ := userName.(string)

	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		log.Default().Println(err)
		return
	}

	ot.JoinDocument(conn, userID, nameStr, int(docID))
}
