package ot

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"ot/db"
	"ot/models"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"gorm.io/gorm"
)

type Book struct {
	mu   sync.RWMutex
	Docs map[int]*models.DocumentModel
}

var GlobalBook *Book

func (b *Book) Get(id int) (*models.DocumentModel, bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	d, ok := b.Docs[id]
	return d, ok
}

func (b *Book) Set(doc *models.DocumentModel) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.Docs[doc.ID] = doc
}

func (b *Book) ListByUser(userID int) []*models.DocumentModel {
	b.mu.RLock()
	defer b.mu.RUnlock()
	var docs []*models.DocumentModel
	for _, doc := range b.Docs {
		if doc.UserID == userID {
			docs = append(docs, doc)
		}
	}
	return docs
}

func (b *Book) GetOrLoad(id int) (*models.DocumentModel, bool, error) {
	if doc, ok := b.Get(id); ok {
		return doc, true, nil
	}
	if db.DB == nil {
		return nil, false, nil
	}

	var dbDoc models.Document
	if err := db.DB.First(&dbDoc, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, false, nil
		}
		return nil, false, err
	}

	var opRows []models.DocumentOperation
	if err := db.DB.Where("document_id = ?", id).Order("version ASC").Find(&opRows).Error; err != nil {
		return nil, false, err
	}

	history := make([]models.StoredOp, 0, len(opRows))
	for _, row := range opRows {
		var ops []models.OperationModel
		if err := json.Unmarshal([]byte(row.OpJSON), &ops); err != nil {
			return nil, false, fmt.Errorf("corrupt op json for doc %d v%d: %w", id, row.Version, err)
		}
		history = append(history, models.StoredOp{
			UserID:  int(row.UserID),
			Version: row.Version,
			Op:      ops,
		})
	}

	rehydrated := models.NewDocumentModel(
		int(dbDoc.ID),
		int(dbDoc.CreatedByID),
		dbDoc.Title,
		dbDoc.Content,
		dbDoc.Version,
		history,
		dbDoc.UpdatedAt,
	)

	b.mu.Lock()
	defer b.mu.Unlock()
	if existing, ok := b.Docs[id]; ok {
		return existing, true, nil
	}
	b.Docs[id] = rehydrated
	return rehydrated, true, nil
}

type ClientMessage struct {
	// "op" or "cursor"
	Type        string                  `json:"type"`
	BaseVersion int                     `json:"baseVersion"`
	Data        []models.OperationModel `json:"data,omitempty"`
	Cursor      *int                    `json:"cursor,omitempty"`
}

type ServerMessage struct {
	// "init", "op", "ack", "cursor", "error"
	Type    string                  `json:"type"`
	Version int                     `json:"version"`
	UserID  int                     `json:"userId"`
	Name    string                  `json:"name,omitempty"`
	Data    []models.OperationModel `json:"data"`
	Content string                  `json:"content"`
	Cursor  *int                    `json:"cursor"`
	Active  *bool                   `json:"active,omitempty"`
	Error   string                  `json:"error"`
}

type component struct {
	n    int
	text string
	kind byte // 'i' = insert, 'r' = retain, 'd' = delete
}

func normalize(cs []component) []component {
	out := make([]component, 0, len(cs))
	for _, c := range cs {
		if c.kind == 'i' && c.text == "" {
			continue
		}
		if (c.kind == 'r' || c.kind == 'd') && c.n <= 0 {
			continue
		}
		if len(out) > 0 && out[len(out)-1].kind == c.kind {
			out[len(out)-1].text += c.text
			out[len(out)-1].n += c.n
			continue
		}
		out = append(out, c)
	}
	return out
}

func toComponents(op []models.OperationModel) ([]component, error) {
	var out []component
	for _, c := range op {
		set := 0
		if c.Insert != nil {
			set++
		}
		if c.Retain != nil {
			set++
		}
		if c.Delete != nil {
			set++
		}
		if set != 1 {
			return nil, fmt.Errorf("Only One operation allowed")
		}

		switch {

		case c.Insert != nil:
			if *c.Insert != "" {
				out = append(out, component{kind: 'i', text: *c.Insert})
			}
		case c.Retain != nil:
			if *c.Retain < 0 {
				return nil, fmt.Errorf("retain must not be negative")
			}
			if *c.Retain > 0 {
				out = append(out, component{kind: 'r', n: *c.Retain})
			}
		case c.Delete != nil:
			if *c.Delete < 0 {
				return nil, fmt.Errorf("delete must not be negative")
			}
			if *c.Delete > 0 {
				out = append(out, component{kind: 'd', n: *c.Delete})
			}
		}
	}
	return normalize(out), nil
}

func fromComponents(cs []component) []models.OperationModel {
	cs = normalize(cs)
	out := make([]models.OperationModel, 0, len(cs))
	for _, c := range cs {
		switch c.kind {
		case 'i':
			text := c.text
			out = append(out, models.OperationModel{Insert: &text})
		case 'r':
			n := c.n
			out = append(out, models.OperationModel{Retain: &n})
		case 'd':
			n := c.n
			out = append(out, models.OperationModel{Delete: &n})
		}

	}
	return out

}

func applyOp(content string, op []models.OperationModel) (string, error) {
	log.Default().Println("Length of content: ", len(content))
	comps, err := toComponents(op)
	log.Default().Println(len(op), op)
	if err != nil {
		log.Default().Println(err)
		return "", err
	}
	runes := []rune(content)
	var out []rune

	pos := 0
	for _, c := range comps {
		log.Default().Println(string(c.kind))
		switch c.kind {

		case 'r':
			if pos+c.n > len(runes) {
				return "", fmt.Errorf("Error 1: out of bound %d", c.n)
			}
			out = append(out, runes[pos:pos+c.n]...)
			pos += c.n
		case 'd':
			if pos+c.n > len(runes) {
				return "", fmt.Errorf("Error 2: out of bound: %d", c.n)
			}
			pos += c.n
		case 'i':
			log.Default().Println([]rune(c.text))
			out = append(out, []rune(c.text)...)
			log.Default().Println(out)
		}
	}
	out = append(out, runes[pos:]...)
	return string(out), nil
}

func transformOp(incoming, against []models.OperationModel, incomingUserID, againstUserID int) ([]models.OperationModel, error) {
	in, err := toComponents(incoming)
	if err != nil {
		return nil, err
	}
	ag, err := toComponents(against)
	if err != nil {
		return nil, err
	}
	var out []component
	i, j := 0, 0
	for i < len(in) || j < len(ag) {
		if i < len(in) && in[i].kind == 'i' && j < len(ag) && ag[j].kind == 'i' {
			// Tie-break concurrent inserts at the same position by site priority (userID),
			// falling back to lexicographical order if the same user submits concurrently.
			if incomingUserID < againstUserID || (incomingUserID == againstUserID && in[i].text < ag[j].text) {
				out = append(out, in[i])
				i++
			} else {
				out = append(out, component{kind: 'r', n: len([]rune(ag[j].text))})
				j++
			}
			continue
		}
		if j < len(ag) && ag[j].kind == 'i' {
			out = append(out, component{kind: 'r', n: len([]rune(ag[j].text))})
			j++
			continue
		}
		if i < len(in) && in[i].kind == 'i' {
			out = append(out, in[i])
			i++
			continue
		}
		if i >= len(in) {
			break
		}
		if j >= len(ag) {
			out = append(out, in[i])
			i++
			continue
		}
		n := min(in[i].n, ag[j].n)
		switch {
		case in[i].kind == 'r' && ag[j].kind == 'r':
			out = append(out, component{kind: 'r', n: n})
		case in[i].kind == 'd' && ag[j].kind == 'r':
			out = append(out, component{kind: 'd', n: n})
			// retain-against-delete and delete-against-delete both vanish:
			// the text is already gone, so there is nothing to keep or delete.
		}
		in[i].n -= n
		ag[j].n -= n
		if in[i].n == 0 {
			i++
		}
		if ag[j].n == 0 {
			j++
		}
	}
	return fromComponents(out), nil
}

func sendTo(c *models.Client, msg ServerMessage) error {
	log.Default().Println("TO: ", msg.UserID, msg.Content)
	c.Lock()
	defer c.Unlock()
	return c.Conn.WriteJSON(msg)
}

// user cursor postion
// user operations
// logging
func JoinDocument(conn *websocket.Conn, user_id int, user_name string, doc_id int) {
	doc, ok, err := GlobalBook.GetOrLoad(doc_id)
	if err != nil {
		log.Printf("doc %d load error: %v", doc_id, err)
		conn.WriteJSON(ServerMessage{Type: "error", Error: "failed to load document"})
		conn.Close()
		return
	}
	if !ok {
		conn.WriteJSON(ServerMessage{Type: "error", Error: "document not found"})
		conn.Close()
		return
	}

	client := &models.Client{Conn: conn, Name: user_name}
	doc.Lock()
	doc.Clients[user_id] = client
	content, version := doc.Content, doc.DocumentVersion
	doc.Unlock()

	defer func() {
		removed := false
		doc.Lock()
		if current, ok := doc.Clients[user_id]; ok && current == client {
			delete(doc.Clients, user_id)
			removed = true
		}
		doc.Unlock()
		if removed {
			broadcastCursorLeave(doc, user_id, user_name)
		}
		conn.Close()
	}()

	if err := sendTo(client, ServerMessage{Type: "init", Version: version, Content: content}); err != nil {
		log.Printf("doc %d: init to user %d failed: %v", doc_id, user_id, err)
		return
	}

	conn.SetReadLimit(1 << 20)
	conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	conn.SetPongHandler(func(string) error {
		conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		return nil
	})

	for {
		messageType, data, err := conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				log.Printf("doc %d user %d read error: %v", doc_id, user_id, err)
			}
			return
		}
		if messageType != websocket.TextMessage {
			continue
		}
		var msg ClientMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			sendTo(client, ServerMessage{Type: "error", Error: "bad message: " + err.Error()})
			continue
		}
		log.Default().Println(msg.Type)
		switch msg.Type {
		case "op":
			handleOp(doc, client, user_id, msg)
		case "cursor":
			if msg.Cursor != nil {
				broadcastCursor(doc, user_id, user_name, *msg.Cursor)
			}
		default:
			sendTo(client, ServerMessage{Type: "error", Error: "unknown message type: " + msg.Type})
		}
	}
}

func persistAcceptedOp(docID, userID, prevVersion, nextVersion int, newContent string, transformed []models.OperationModel, now time.Time) error {
	if db.DB == nil {
		return nil
	}
	opJSON, err := json.Marshal(transformed)
	if err != nil {
		return err
	}
	return db.DB.Transaction(func(tx *gorm.DB) error {
		opRow := models.DocumentOperation{
			DocumentID: uint(docID),
			Version:    nextVersion,
			UserID:     uint(userID),
			OpJSON:     string(opJSON),
			CreatedAt:  now,
		}
		if err := tx.Create(&opRow).Error; err != nil {
			return err
		}
		res := tx.Model(&models.Document{}).
			Where("id = ? AND version = ?", docID, prevVersion).
			Updates(map[string]any{
				"content":    newContent,
				"version":    nextVersion,
				"updated_at": now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return fmt.Errorf("expected 1 document row updated for doc %d v%d, got %d", docID, prevVersion, res.RowsAffected)
		}
		return nil
	})
}

func handleOp(doc *models.DocumentModel, sender *models.Client, userId int, msg ClientMessage) {

	if len(msg.Data) == 0 {
		doc.RLock()
		version := doc.DocumentVersion
		doc.RUnlock()
		sendTo(sender, ServerMessage{Type: "error", Version: version, Error: "empty operation"})
		return
	}
	doc.Lock()

	if msg.BaseVersion < 0 || msg.BaseVersion > doc.DocumentVersion {
		version := doc.DocumentVersion
		doc.Unlock()
		sendTo(sender, ServerMessage{
			Type:    "error",
			Version: version,
			Error:   fmt.Sprintf("stale baseVersion %d, server is at %d", msg.BaseVersion, version),
		})
		return
	}
	if msg.BaseVersion < doc.DocumentVersion && len(doc.History) < doc.DocumentVersion {
		version := doc.DocumentVersion
		doc.Unlock()
		sendTo(sender, ServerMessage{
			Type:    "error",
			Version: version,
			Error:   fmt.Sprintf("incomplete history at version %d", version),
		})
		return
	}

	transformed := msg.Data
	var err error
	for _, h := range doc.History[msg.BaseVersion:] {
		transformed, err = transformOp(transformed, h.Op, userId, h.UserID)
		if err != nil {
			version := doc.DocumentVersion
			doc.Unlock()
			sendTo(sender, ServerMessage{Type: "error", Version: version, Error: err.Error()})
			log.Default().Println(err)
			return
		}
	}
	newContent, err := applyOp(doc.Content, transformed)
	log.Default().Println("NEW CONTENT: ", newContent)
	if err != nil {
		version := doc.DocumentVersion
		doc.Unlock()
		sendTo(sender, ServerMessage{Type: "error", Version: version, Error: err.Error()})
		return
	}
	nextVersion := doc.DocumentVersion + 1
	now := time.Now()
	if err := persistAcceptedOp(doc.ID, userId, doc.DocumentVersion, nextVersion, newContent, transformed, now); err != nil {
		version := doc.DocumentVersion
		doc.Unlock()
		sendTo(sender, ServerMessage{Type: "error", Version: version, Error: "failed to persist operation"})
		log.Printf("doc %d persist op v%d failed: %v", doc.ID, nextVersion, err)
		return
	}
	doc.Content = newContent
	doc.DocumentVersion = nextVersion
	doc.UpdatedAt = now
	doc.History = append(doc.History, models.StoredOp{UserID: userId, Version: nextVersion, Op: transformed})
	version := doc.DocumentVersion
	peers := make(map[int]*models.Client, len(doc.Clients))
	for id, c := range doc.Clients {
		peers[id] = c
	}
	doc.Unlock()

	if err := sendTo(sender, ServerMessage{Type: "ack", Version: version, UserID: userId, Data: transformed}); err != nil {
		log.Printf("doc %d ack to user %d failed: %v", doc.ID, userId, err)
	}

	broadcastOp(doc, peers, userId, version, transformed)
}

func broadcastOp(doc *models.DocumentModel, peers map[int]*models.Client, from, docuemntVersion int, transformed []models.OperationModel) {
	var dead []int
	for id, c := range peers {
		if id == from {
			continue
		}
		if err := sendTo(c, ServerMessage{Type: "op", Version: docuemntVersion, UserID: from, Data: transformed}); err != nil {
			log.Printf("doc %d broadcast to user %d failed: %v", doc.ID, id, err)
			dead = append(dead, id)
		}
	}
	if len(dead) > 0 {
		doc.Lock()
		for _, id := range dead {
			if c, ok := doc.Clients[id]; ok {
				delete(doc.Clients, id)
				c.Conn.Close()
			}
		}
		doc.Unlock()
	}
}

func broadcastCursor(doc *models.DocumentModel, from int, userName string, pos int) {
	broadcastCursorState(doc, from, userName, &pos, true)
}

func broadcastCursorLeave(doc *models.DocumentModel, from int, userName string) {
	broadcastCursorState(doc, from, userName, nil, false)
}

func broadcastCursorState(doc *models.DocumentModel, from int, userName string, pos *int, active bool) {
	doc.RLock()
	version := doc.DocumentVersion
	peers := make(map[int]*models.Client, len(doc.Clients))
	for id, c := range doc.Clients {
		peers[id] = c
	}
	doc.RUnlock()
	for id, c := range peers {
		if id == from {
			continue
		}
		sendTo(c, ServerMessage{
			Type:    "cursor",
			Version: version,
			UserID:  from,
			Name:    userName,
			Cursor:  pos,
			Active:  &active,
		})
	}
}
