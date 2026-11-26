package handler

import (
	"log"
	"net/http"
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
	var body struct {
		User_id int `json:"user_id"`
	}
	if err := c.ShouldBindBodyWithJSON(&body); err != nil {
		log.Default().Println(err)
		c.JSON(400, gin.H{"Error": err.Error()})
		return
	}
	log.Println(body)
	UserID := body.User_id
	doc := models.CreateDocument(int(UserID))

	(*ot.GlobalBook).Docs[doc.ID] = doc

	c.JSON(200, gin.H{"id": doc.ID})
}

func JoinDocHandler(c *gin.Context) {
	log.Default().Println(c.Param("id"))
	doc_id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		log.Default().Println(err)
		c.JSON(400, err)
		return
	}
	var user_id int64
	if c.GetHeader("user_id") == "" {
		user_id, err = strconv.ParseInt(c.Query("user_id"), 10, 64)
	} else {
		user_id, err = strconv.ParseInt(c.GetHeader("user_id"), 10, 64)
	}

	if err != nil {
		log.Default().Println(err)
		c.JSON(400, gin.H{"Error": err.Error()})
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
