package main

import (
	"ot/handler"
	"ot/ot"

	"github.com/gin-gonic/gin"
)

func init() {
	ot.GlobalBook = &ot.Book{}
}
func main() {
	r := gin.Default()
	r.POST("/new-doc", handler.NewDocHandler)
	r.GET("/join-doc/:id", handler.JoinDocHandler)

	r.Run(":8080")
}
