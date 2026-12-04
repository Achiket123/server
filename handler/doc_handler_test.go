package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"ot/auth"
	"ot/models"
	"ot/ot"
	"ot/utils"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"gorm.io/gorm"
)

func TestNewDocAndJoinDocWithAuthAndCursors(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("JWT_SECRET", "doc-handler-test-secret")
	ot.GlobalBook = &ot.Book{Docs: make(map[int]*models.DocumentModel)}

	r := gin.New()
	r.POST("/new-doc", auth.AuthMiddleware(), NewDocHandler)
	r.GET("/join-doc/:id", auth.WSAuthMiddleware(), JoinDocHandler)

	srv := httptest.NewServer(r)
	defer srv.Close()

	alice := models.UserModel{Model: gorm.Model{ID: 11}, Name: "Alice", Email: "alice@example.com"}
	bob := models.UserModel{Model: gorm.Model{ID: 22}, Name: "Bob", Email: "bob@example.com"}

	aliceToken, err := utils.GenerateAccessToken(alice)
	if err != nil {
		t.Fatalf("GenerateAccessToken alice: %v", err)
	}
	bobToken, err := utils.GenerateAccessToken(bob)
	if err != nil {
		t.Fatalf("GenerateAccessToken bob: %v", err)
	}

	// Unauthenticated /new-doc fails with 401
	resp, err := http.Post(srv.URL+"/new-doc", "application/json", nil)
	if err != nil {
		t.Fatalf("POST /new-doc: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", resp.StatusCode)
	}

	// Authenticated /new-doc without user_id in body creates doc owned by alice (ID 11)
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/new-doc", nil)
	req.Header.Set("Authorization", "Bearer "+aliceToken)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("authenticated POST /new-doc: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	var newDocResp struct {
		ID int `json:"id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&newDocResp); err != nil {
		t.Fatalf("decode /new-doc: %v", err)
	}
	doc, ok := ot.GlobalBook.Get(newDocResp.ID)
	if !ok {
		t.Fatalf("document %d not found in GlobalBook", newDocResp.ID)
	}
	if doc.UserID != 11 {
		t.Fatalf("expected creator UserID=11, got %d", doc.UserID)
	}

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/join-doc/" + strconv.Itoa(newDocResp.ID)

	// Unauthenticated WS upgrade rejected with 401
	_, wsResp, err := websocket.DefaultDialer.Dial(wsURL+"?user_id=999", nil)
	if err == nil {
		t.Fatal("expected unauthenticated WS dial to fail")
	}
	if wsResp == nil || wsResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated WS dial, got %v", wsResp)
	}

	// Alice connects via ?token= (even with bogus user_id=999 in query, server must use token ID 11)
	aliceConn, _, err := websocket.DefaultDialer.Dial(wsURL+"?token="+aliceToken+"&user_id=999", nil)
	if err != nil {
		t.Fatalf("alice dial failed: %v", err)
	}
	defer aliceConn.Close()

	var initMsg ot.ServerMessage
	if err := aliceConn.ReadJSON(&initMsg); err != nil {
		t.Fatalf("alice read init: %v", err)
	}
	if initMsg.Type != "init" {
		t.Fatalf("expected init, got %+v", initMsg)
	}

	// Bob connects via Authorization header
	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+bobToken)
	bobConn, _, err := websocket.DefaultDialer.Dial(wsURL, headers)
	if err != nil {
		t.Fatalf("bob dial failed: %v", err)
	}

	var bobInit ot.ServerMessage
	if err := bobConn.ReadJSON(&bobInit); err != nil {
		t.Fatalf("bob read init: %v", err)
	}

	// Bob sends cursor position 5
	pos := 5
	if err := bobConn.WriteJSON(ot.ClientMessage{Type: "cursor", Cursor: &pos}); err != nil {
		t.Fatalf("bob write cursor: %v", err)
	}

	aliceConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var cursorMsg ot.ServerMessage
	if err := aliceConn.ReadJSON(&cursorMsg); err != nil {
		t.Fatalf("alice read cursor: %v", err)
	}
	if cursorMsg.Type != "cursor" || cursorMsg.UserID != 22 || cursorMsg.Name != "Bob" || cursorMsg.Cursor == nil || *cursorMsg.Cursor != 5 || cursorMsg.Active == nil || !*cursorMsg.Active {
		t.Fatalf("unexpected cursor broadcast: %+v", cursorMsg)
	}

	// Bob disconnects -> Alice receives cursor leave (active=false)
	bobConn.Close()
	aliceConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var leaveMsg ot.ServerMessage
	if err := aliceConn.ReadJSON(&leaveMsg); err != nil {
		t.Fatalf("alice read cursor leave: %v", err)
	}
	if leaveMsg.Type != "cursor" || leaveMsg.UserID != 22 || leaveMsg.Name != "Bob" || leaveMsg.Active == nil || *leaveMsg.Active {
		t.Fatalf("unexpected leave broadcast: %+v", leaveMsg)
	}
}

func TestListDocsAndOptionalTitle(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("JWT_SECRET", "list-docs-test-secret")
	ot.GlobalBook = &ot.Book{Docs: make(map[int]*models.DocumentModel)}

	r := gin.New()
	r.POST("/new-doc", auth.AuthMiddleware(), NewDocHandler)
	r.GET("/docs", auth.AuthMiddleware(), ListDocsHandler)

	srv := httptest.NewServer(r)
	defer srv.Close()

	alice := models.UserModel{Model: gorm.Model{ID: 11}, Name: "Alice", Email: "alice@example.com"}
	bob := models.UserModel{Model: gorm.Model{ID: 22}, Name: "Bob", Email: "bob@example.com"}

	aliceToken, err := utils.GenerateAccessToken(alice)
	if err != nil {
		t.Fatalf("GenerateAccessToken alice: %v", err)
	}
	bobToken, err := utils.GenerateAccessToken(bob)
	if err != nil {
		t.Fatalf("GenerateAccessToken bob: %v", err)
	}

	// Unauthenticated GET /docs returns 401.
	unauthResp, err := http.Get(srv.URL + "/docs")
	if err != nil {
		t.Fatalf("GET /docs unauth: %v", err)
	}
	unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauth GET /docs, got %d", unauthResp.StatusCode)
	}

	// Alice creates a doc with a custom title.
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/new-doc", bytes.NewBufferString(`{"title":"Design Notes"}`))
	req.Header.Set("Authorization", "Bearer "+aliceToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /new-doc with title: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	var created struct {
		ID    int    `json:"id"`
		Title string `json:"title"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatalf("decode created: %v", err)
	}
	if created.Title != "Design Notes" {
		t.Fatalf("expected title %q, got %q", "Design Notes", created.Title)
	}

	// Alice creates a second doc with no body -> defaults to Untitled.
	req2, _ := http.NewRequest(http.MethodPost, srv.URL+"/new-doc", nil)
	req2.Header.Set("Authorization", "Bearer "+aliceToken)
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatalf("POST /new-doc without body: %v", err)
	}
	resp2.Body.Close()

	// Alice's GET /docs lists her 2 documents.
	listReq, _ := http.NewRequest(http.MethodGet, srv.URL+"/docs", nil)
	listReq.Header.Set("Authorization", "Bearer "+aliceToken)
	listResp, err := http.DefaultClient.Do(listReq)
	if err != nil {
		t.Fatalf("GET /docs alice: %v", err)
	}
	defer listResp.Body.Close()
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", listResp.StatusCode)
	}
	var aliceList struct {
		Docs []DocSummary `json:"docs"`
	}
	if err := json.NewDecoder(listResp.Body).Decode(&aliceList); err != nil {
		t.Fatalf("decode alice docs: %v", err)
	}
	if len(aliceList.Docs) != 2 {
		t.Fatalf("expected 2 docs for alice, got %d", len(aliceList.Docs))
	}

	// Bob's GET /docs returns an empty non-nil list.
	bobReq, _ := http.NewRequest(http.MethodGet, srv.URL+"/docs", nil)
	bobReq.Header.Set("Authorization", "Bearer "+bobToken)
	bobResp, err := http.DefaultClient.Do(bobReq)
	if err != nil {
		t.Fatalf("GET /docs bob: %v", err)
	}
	defer bobResp.Body.Close()
	var bobList struct {
		Docs []DocSummary `json:"docs"`
	}
	if err := json.NewDecoder(bobResp.Body).Decode(&bobList); err != nil {
		t.Fatalf("decode bob docs: %v", err)
	}
	if bobList.Docs == nil || len(bobList.Docs) != 0 {
		t.Fatalf("expected empty non-nil docs list for bob, got %#v", bobList.Docs)
	}
}
