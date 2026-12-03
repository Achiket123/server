package ot

import (
	"encoding/json"
	"fmt"
	"log"
	"ot/models"
	"sync"
	"time"

	"github.com/gorilla/websocket"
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

// func normalize(cs []component) []component {
// 	var out []component
// 	for _, c := range cs {
// 		if c.kind == 'i' && c.text == "" {
// 			continue
// 		}
// 		if c.kind == 'i' && c.n == 0 {
// 			out = append(out, c)
// 			continue
// 		}
// 		if len(out) > 0 && out[len(out)-1].kind == c.kind {
// 			out[len(out)-1].text += c.text
// 			out[len(out)-1].n += c.n
// 			continue
//
// 		}
// 		out = append(out, c)
//
// 	}
// 	return out
// }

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
	return out, nil
}

func fromComponents(cs []component) []models.OperationModel {
	var out []models.OperationModel
	for _, c := range cs {
		switch c.kind {
		case 'i':
			out = append(out, models.OperationModel{Insert: &c.text})
		case 'r':
			out = append(out, models.OperationModel{Retain: &c.n})
		case 'd':
			out = append(out, models.OperationModel{Delete: &c.n})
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
			// Yeah i mean i should probably use timestamp here
			// will figure it out shortly
			if incomingUserID < againstUserID {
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
	doc, ok := GlobalBook.Get(doc_id)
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

func handleOp(doc *models.DocumentModel, sender *models.Client, userId int, msg ClientMessage) {

	if len(msg.Data) == 0 {
		sendTo(sender, ServerMessage{Type: "error", Error: "empty operation"})
		return
	}
	doc.Lock()

	if msg.BaseVersion < 0 || msg.BaseVersion > doc.DocumentVersion {
		version := doc.DocumentVersion
		doc.Unlock()
		sendTo(sender, ServerMessage{Type: "error", Error: fmt.Sprintf("stale baseVersion %d, server is at %d", msg.BaseVersion, version)})
		return
	}

	transformed := msg.Data
	var err error
	for _, h := range doc.History[msg.BaseVersion:] {
		transformed, err = transformOp(transformed, h.Op, userId, h.UserID)
		if err != nil {
			doc.Unlock()
			sendTo(sender, ServerMessage{Type: "error", Error: err.Error()})
			log.Default().Println(err)
			return
		}
	}
	newContent, err := applyOp(doc.Content, transformed)
	log.Default().Println("NEW CONTENT: ", newContent)
	if err != nil {
		doc.Unlock()
		sendTo(sender, ServerMessage{Type: "error", Error: err.Error()})
		return
	}
	doc.Content = newContent
	doc.DocumentVersion++
	doc.History = append(doc.History, models.StoredOp{UserID: userId, Version: doc.DocumentVersion, Op: transformed})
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
