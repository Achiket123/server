package handler

import (
	"log"
	"net/http"
	"ot/auth"
	"ot/models"
	"ot/ot"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin:     func(r *http.Request) bool { return true },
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

	doc := models.CreateDocument(userID)
	ot.GlobalBook.Set(doc)

	c.JSON(http.StatusOK, gin.H{"id": doc.ID})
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
