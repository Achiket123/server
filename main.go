package main

import (
	"log"
	"net/http"
	"ot/auth"
	"ot/db"
	"ot/handler"
	"ot/models"
	"ot/ot"

	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
)

func init() {
	godotenv.Load()
	ot.GlobalBook = &ot.Book{Docs: make(map[int]*models.DocumentModel)}
	db.DB = db.InitDB()
}

func CORSMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")

		allowedOrigins := map[string]bool{
			"http://localhost:3000":  true,
			"http://localhost:5173":  true,
			"*":                      true,
			"http://localhost:43931": true,
		}

		if allowedOrigins[origin] || allowedOrigins["*"] {
			c.Header("Access-Control-Allow-Origin", "*")
			c.Header("Vary", "Origin")
		}

		c.Header(
			"Access-Control-Allow-Methods",
			"GET, POST, PUT, PATCH, DELETE, OPTIONS",
		)

		c.Header(
			"Access-Control-Allow-Headers",
			"Origin, Content-Type, Accept, Authorization",
		)

		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}

		c.Next()
	}
}

func main() {
	r := gin.Default()
	r.Use(CORSMiddleware())

	authGroup := r.Group("/auth")
	{
		authGroup.POST("/register", auth.RegisterHandler)
		authGroup.POST("/login", auth.LoginHandler)
		authGroup.POST("/refresh", auth.RefreshHandler)
		authGroup.POST("/logout", auth.LogoutHandler)
	}

	r.POST("/new-doc", auth.AuthMiddleware(), handler.NewDocHandler)
	r.GET("/docs", auth.AuthMiddleware(), handler.ListDocsHandler)
	r.GET("/join-doc/:id", auth.WSAuthMiddleware(), handler.JoinDocHandler)

	port := 8080
	log.Default().Println("Server Running at port: ", port)
	r.Run(":8080")
}
