package ot

import (
	"encoding/json"
	"io"
	"log"
	"ot/models"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

type Book map[int]*models.DocumentModel

var GlobalBook *Book

// user cursor postion
// user operations
// logging
func JoinDocument(conn *websocket.Conn, user_id int, doc_id int) {
	doc := (*GlobalBook)[doc_id]
	log.Default().Println(doc.ID)
	for {
		messageType, data, err := conn.ReadMessage()
		log.Default().Println(messageType)
		if err == io.EOF {
			conn.Close()
			return
		} else if err != nil {
			log.Default().Println(err)
			return
		}
		if messageType == websocket.TextMessage {
			op := models.OperationModel{}
			err := json.Unmarshal(data, &op)
			if err != nil {
				conn.WriteJSON(gin.H{"Error": err})
			}
			// Processing the operations
			processOp(doc, &op)
			log.Default().Println(doc.Content)

		} else {
			conn.Close()
			return
		}
	}

}

func processOp(doc *models.DocumentModel, op *models.OperationModel) {
	if len(doc.Content) == 0 {
		if op.Type == "insert" {
			doc.Content = append(doc.Content, op.Data)
		}
	} else {
		if op.Type == "insert" {
			if op.Start.Line >= len(doc.Content) {
				doc.Content = append(doc.Content, op.Data)
			} else {
				if op.Start.Index >= len(doc.Content[op.Start.Line]) {
					doc.Content[op.Start.Line] += op.Data
				} else {
					doc.Content[op.Start.Line] =
						doc.Content[op.Start.Line][:op.Start.Index] +
							op.Data +
							doc.Content[op.Start.Line][op.Start.Index:]
				}

			}
		}
	}
}
