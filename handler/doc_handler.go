package handler

import (
	"log"
	"ot/models"
	"ot/ot"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
}

func NewDocHandler(c *gin.Context) {
	body := make(map[string]any)
	if err := c.ShouldBind(&body); err != nil {
		c.JSON(400, gin.H{"Error": err})
		return
	}
	log.Println(body)
	UserID := body["user_id"].(float64)
	doc := models.CreateDocument(int(UserID))
	(*ot.GlobalBook)[doc.ID] = doc

	c.JSON(200, gin.H{"id": doc.ID})
}

func JoinDocHandler(c *gin.Context) {
	doc_id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		log.Default().Println(err)
		c.JSON(400, err)
		return
	}
	user_id, err := strconv.ParseInt(c.GetHeader("user_id"), 10, 64)

	if err != nil {
		log.Default().Println(err)
		c.JSON(400, err)
		return
	}
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		log.Default().Println(err)
		c.JSON(400, gin.H{"Error": err})
		return
	}
	ot.JoinDocument(conn, int(user_id), int(doc_id))

}
