package ot

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"ot/models"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

func ins(s string) models.OperationModel { return models.OperationModel{Insert: &s} }
func ret(n int) models.OperationModel    { return models.OperationModel{Retain: &n} }
func del(n int) models.OperationModel    { return models.OperationModel{Delete: &n} }

func applySeq(t *testing.T, state string, ops ...[]models.OperationModel) string {
	t.Helper()
	cur := state
	for idx, op := range ops {
		next, err := applyOp(cur, op)
		if err != nil {
			t.Fatalf("applyOp step %d (%+v) on %q failed: %v", idx, op, cur, err)
		}
		cur = next
	}
	return cur
}

func TestPaperWorkedExampleInsertVsDelete(t *testing.T) {
	// Leung (2013) section "Basic example", adapted from word positions to character offsets:
	// "operational transformation is very fun"
	// OA inserts "using " at index 0; OB deletes "very " at index 30.
	initial := "operational transformation is very fun"
	oa := []models.OperationModel{ins("using ")}
	ob := []models.OperationModel{ret(30), del(5)}

	oaPrime, err := transformOp(oa, ob, 1, 2)
	if err != nil {
		t.Fatalf("transformOp(oa, ob): %v", err)
	}
	obPrime, err := transformOp(ob, oa, 2, 1)
	if err != nil {
		t.Fatalf("transformOp(ob, oa): %v", err)
	}

	resAB := applySeq(t, initial, oa, obPrime)
	resBA := applySeq(t, initial, ob, oaPrime)

	want := "using operational transformation is fun"
	if resAB != want {
		t.Fatalf("S ○ OA ○ OB' = %q, want %q", resAB, want)
	}
	if resBA != want {
		t.Fatalf("S ○ OB ○ OA' = %q, want %q", resBA, want)
	}
}

func TestConcurrentInsertInsertTieBreakCP1(t *testing.T) {
	initial := "world"

	// Distinct users at position 0: lower userID wins left position.
	oa := []models.OperationModel{ins("hello ")}
	ob := []models.OperationModel{ins("dear ")}

	oaPrime, err := transformOp(oa, ob, 1, 2)
	if err != nil {
		t.Fatalf("transformOp(oa, ob): %v", err)
	}
	obPrime, err := transformOp(ob, oa, 2, 1)
	if err != nil {
		t.Fatalf("transformOp(ob, oa): %v", err)
	}

	res1 := applySeq(t, initial, oa, obPrime)
	res2 := applySeq(t, initial, ob, oaPrime)
	want := "hello dear world"
	if res1 != want || res2 != want {
		t.Fatalf("distinct-user insert/insert did not converge: %q vs %q (want %q)", res1, res2, want)
	}

	// Same userID (e.g., two concurrent sessions of the same user) must still satisfy CP1.
	oaSamePrime, err := transformOp(oa, ob, 7, 7)
	if err != nil {
		t.Fatalf("transformOp same user (oa, ob): %v", err)
	}
	obSamePrime, err := transformOp(ob, oa, 7, 7)
	if err != nil {
		t.Fatalf("transformOp same user (ob, oa): %v", err)
	}
	same1 := applySeq(t, initial, oa, obSamePrime)
	same2 := applySeq(t, initial, ob, oaSamePrime)
	if same1 != same2 {
		t.Fatalf("same-user insert/insert violated CP1: %q != %q", same1, same2)
	}
}

func TestDeleteDeleteAndRetainDelete(t *testing.T) {
	cases := []struct {
		name    string
		initial string
		oa      []models.OperationModel
		ob      []models.OperationModel
		want    string
	}{
		{
			name:    "identical delete produces empty op and converges",
			initial: "abcd",
			oa:      []models.OperationModel{del(4)},
			ob:      []models.OperationModel{del(4)},
			want:    "",
		},
		{
			name:    "overlapping deletes converge",
			initial: "abcdef",
			oa:      []models.OperationModel{ret(1), del(3)}, // deletes "bcd"
			ob:      []models.OperationModel{ret(2), del(3)}, // deletes "cde"
			want:    "af",
		},
		{
			name:    "retain inside deleted range shifts insert after delete",
			initial: "abcdef",
			oa:      []models.OperationModel{ret(3), ins("X")}, // insert between c and d
			ob:      []models.OperationModel{ret(1), del(4)},   // delete "bcde"
			want:    "aXf",
		},
		{
			name:    "delete across concurrent insert preserves inserted text",
			initial: "abcd",
			oa:      []models.OperationModel{del(4)},
			ob:      []models.OperationModel{ret(2), ins("XY")},
			want:    "XY",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			oaPrime, err := transformOp(tc.oa, tc.ob, 1, 2)
			if err != nil {
				t.Fatalf("transformOp(oa, ob): %v", err)
			}
			obPrime, err := transformOp(tc.ob, tc.oa, 2, 1)
			if err != nil {
				t.Fatalf("transformOp(ob, oa): %v", err)
			}

			resAB := applySeq(t, tc.initial, tc.oa, obPrime)
			resBA := applySeq(t, tc.initial, tc.ob, oaPrime)
			if resAB != tc.want || resBA != tc.want {
				t.Fatalf("convergence failed: AB=%q BA=%q want=%q", resAB, resBA, tc.want)
			}

			// Verify transformed op JSON never marshals as `"data":null`.
			payload, err := json.Marshal(ServerMessage{Type: "op", Data: oaPrime})
			if err != nil {
				t.Fatalf("marshal ServerMessage: %v", err)
			}
			if strings.Contains(string(payload), `"data":null`) {
				t.Fatalf("ServerMessage.Data marshaled as null instead of []: %s", string(payload))
			}
		})
	}
}

func TestCP1AndCP2ConvergenceProperties(t *testing.T) {
	initial := "abcdef"

	// Test CP2 across representative triples (O, Oa, Ob):
	// IT(IT(O, Oa), Ob') == IT(IT(O, Ob), Oa')
	triples := []struct {
		name string
		o    []models.OperationModel
		oa   []models.OperationModel
		ob   []models.OperationModel
	}{
		{
			name: "three concurrent inserts at same pos",
			o:    []models.OperationModel{ins("Z")},
			oa:   []models.OperationModel{ins("A")},
			ob:   []models.OperationModel{ins("B")},
		},
		{
			name: "insert vs insert vs delete",
			o:    []models.OperationModel{ret(2), ins("X")},
			oa:   []models.OperationModel{ins("A")},
			ob:   []models.OperationModel{ret(1), del(2)},
		},
		{
			name: "delete vs insert vs delete",
			o:    []models.OperationModel{ret(1), del(2)},
			oa:   []models.OperationModel{ret(2), ins("X")},
			ob:   []models.OperationModel{ret(1), del(1)},
		},
		{
			name: "replace vs insert vs delete",
			o:    []models.OperationModel{ret(1), ins("Q"), del(2)},
			oa:   []models.OperationModel{ret(1), ins("A")},
			ob:   []models.OperationModel{del(2)},
		},
	}

	for _, tc := range triples {
		t.Run(tc.name, func(t *testing.T) {
			oaPrime, err := transformOp(tc.oa, tc.ob, 2, 3)
			if err != nil {
				t.Fatalf("IT(oa, ob): %v", err)
			}
			obPrime, err := transformOp(tc.ob, tc.oa, 3, 2)
			if err != nil {
				t.Fatalf("IT(ob, oa): %v", err)
			}

			// Verify CP1 for (oa, ob).
			ab := applySeq(t, initial, tc.oa, obPrime)
			ba := applySeq(t, initial, tc.ob, oaPrime)
			if ab != ba {
				t.Fatalf("CP1 failed: %q != %q", ab, ba)
			}

			// Verify CP2: IT(IT(O, Oa), Ob') == IT(IT(O, Ob), Oa').
			oAgainstA, err := transformOp(tc.o, tc.oa, 1, 2)
			if err != nil {
				t.Fatalf("IT(o, oa): %v", err)
			}
			left, err := transformOp(oAgainstA, obPrime, 1, 3)
			if err != nil {
				t.Fatalf("IT(IT(o, oa), ob'): %v", err)
			}

			oAgainstB, err := transformOp(tc.o, tc.ob, 1, 3)
			if err != nil {
				t.Fatalf("IT(o, ob): %v", err)
			}
			right, err := transformOp(oAgainstB, oaPrime, 1, 2)
			if err != nil {
				t.Fatalf("IT(IT(o, ob), oa'): %v", err)
			}

			if !reflect.DeepEqual(left, right) {
				t.Fatalf("CP2 structural mismatch:\nleft  = %+v\nright = %+v", left, right)
			}

			// Both sides applied after (Oa ○ Ob') and (Ob ○ Oa') must also converge.
			resLeft := applySeq(t, ab, left)
			resRight := applySeq(t, ba, right)
			if resLeft != resRight {
				t.Fatalf("CP2 state mismatch: %q != %q", resLeft, resRight)
			}
		})
	}
}

func TestTwoClientsApplySameOpsInDifferentOrders(t *testing.T) {
	initial := "the quick fox"

	// Client 1 (user 1) performs opA1 then opA2 locally;
	// Client 2 (user 2) concurrently performs opB1 locally.
	// Client 1 receives opB1 after applying [opA1, opA2];
	// Client 2 receives [opA1, opA2] after applying opB1.
	opA1 := []models.OperationModel{ret(10), ins("brown ")}       // "the quick brown fox"
	opA2 := []models.OperationModel{ret(19), ins(" jumps")}       // "the quick brown fox jumps"
	opB1 := []models.OperationModel{ins("Look: "), ret(4), del(6)} // "Look: the fox"

	// Client 1 local state:
	state1 := applySeq(t, initial, opA1, opA2)

	// Client 2 local state:
	state2 := applySeq(t, initial, opB1)

	// Transform opB1 through [opA1, opA2] for Client 1, and transform [opA1, opA2] against opB1 for Client 2.
	bAfterA1, err := transformOp(opB1, opA1, 2, 1)
	if err != nil {
		t.Fatalf("transform opB1 against opA1: %v", err)
	}
	a1AfterB, err := transformOp(opA1, opB1, 1, 2)
	if err != nil {
		t.Fatalf("transform opA1 against opB1: %v", err)
	}

	bAfterA1A2, err := transformOp(bAfterA1, opA2, 2, 1)
	if err != nil {
		t.Fatalf("transform bAfterA1 against opA2: %v", err)
	}
	a2AfterB, err := transformOp(opA2, bAfterA1, 1, 2)
	if err != nil {
		t.Fatalf("transform opA2 against bAfterA1: %v", err)
	}

	final1 := applySeq(t, state1, bAfterA1A2)
	final2 := applySeq(t, state2, a1AfterB, a2AfterB)

	want := "Look: the brown fox jumps"
	if final1 != want || final2 != want {
		t.Fatalf("two-client convergence failed: client1=%q client2=%q want=%q", final1, final2, want)
	}
}

func TestServerCausalityAndStaleBaseVersion(t *testing.T) {
	gin.SetMode(gin.TestMode)
	GlobalBook = &Book{Docs: make(map[int]*models.DocumentModel)}

	doc := models.CreateDocument(1)
	GlobalBook.Set(doc)

	r := gin.New()
	r.GET("/ws/:id", func(c *gin.Context) {
		uid := 1
		if c.Query("user") == "2" {
			uid = 2
		} else if c.Query("user") == "3" {
			uid = 3
		}
		upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
		conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
		if err != nil {
			return
		}
		JoinDocument(conn, uid, "User", doc.ID)
	})

	srv := httptest.NewServer(r)
	defer srv.Close()
	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/" + strconv.Itoa(doc.ID)

	c1, _, err := websocket.DefaultDialer.Dial(wsBase+"?user=1", nil)
	if err != nil {
		t.Fatalf("dial c1: %v", err)
	}
	defer c1.Close()

	c2, _, err := websocket.DefaultDialer.Dial(wsBase+"?user=2", nil)
	if err != nil {
		t.Fatalf("dial c2: %v", err)
	}
	defer c2.Close()

	var init1, init2 ServerMessage
	if err := c1.ReadJSON(&init1); err != nil || init1.Type != "init" || init1.Version != 0 {
		t.Fatalf("unexpected init1: %+v err=%v", init1, err)
	}
	if err := c2.ReadJSON(&init2); err != nil || init2.Type != "init" || init2.Version != 0 {
		t.Fatalf("unexpected init2: %+v err=%v", init2, err)
	}

	// User 1 commits op at baseVersion=0 -> server moves to version 1.
	if err := c1.WriteJSON(ClientMessage{
		Type:        "op",
		BaseVersion: 0,
		Data:        []models.OperationModel{ins("hello ")},
	}); err != nil {
		t.Fatalf("c1 write op: %v", err)
	}

	c1.SetReadDeadline(time.Now().Add(2 * time.Second))
	var ack1 ServerMessage
	if err := c1.ReadJSON(&ack1); err != nil || ack1.Type != "ack" || ack1.Version != 1 {
		t.Fatalf("unexpected ack1: %+v err=%v", ack1, err)
	}

	c2.SetReadDeadline(time.Now().Add(2 * time.Second))
	var bcast2 ServerMessage
	if err := c2.ReadJSON(&bcast2); err != nil || bcast2.Type != "op" || bcast2.Version != 1 {
		t.Fatalf("unexpected bcast2: %+v err=%v", bcast2, err)
	}

	// User 2 sends an op with stale baseVersion=0 (behind server version 1):
	// server must transform it against History[0:] instead of dropping or erroring.
	if err := c2.WriteJSON(ClientMessage{
		Type:        "op",
		BaseVersion: 0,
		Data:        []models.OperationModel{ins("world")},
	}); err != nil {
		t.Fatalf("c2 write stale op: %v", err)
	}

	c2.SetReadDeadline(time.Now().Add(2 * time.Second))
	var ack2 ServerMessage
	if err := c2.ReadJSON(&ack2); err != nil || ack2.Type != "ack" || ack2.Version != 2 {
		t.Fatalf("expected transformed ack at version 2, got %+v err=%v", ack2, err)
	}

	c1.SetReadDeadline(time.Now().Add(2 * time.Second))
	var bcast1 ServerMessage
	if err := c1.ReadJSON(&bcast1); err != nil || bcast1.Type != "op" || bcast1.Version != 2 {
		t.Fatalf("expected op broadcast at version 2, got %+v err=%v", bcast1, err)
	}

	// Future baseVersion (> 2) must return error WITH current server Version (2).
	if err := c1.WriteJSON(ClientMessage{
		Type:        "op",
		BaseVersion: 99,
		Data:        []models.OperationModel{ins("!")},
	}); err != nil {
		t.Fatalf("c1 write future baseVersion op: %v", err)
	}

	c1.SetReadDeadline(time.Now().Add(2 * time.Second))
	var errMsg ServerMessage
	if err := c1.ReadJSON(&errMsg); err != nil {
		t.Fatalf("c1 read error msg: %v", err)
	}
	if errMsg.Type != "error" || errMsg.Version != 2 {
		t.Fatalf("expected error with Version=2, got %+v", errMsg)
	}

	// Late-joining client receives current content and version=2 in init.
	c3, _, err := websocket.DefaultDialer.Dial(wsBase+"?user=3", nil)
	if err != nil {
		t.Fatalf("dial c3: %v", err)
	}
	defer c3.Close()

	c3.SetReadDeadline(time.Now().Add(2 * time.Second))
	var init3 ServerMessage
	if err := c3.ReadJSON(&init3); err != nil {
		t.Fatalf("c3 read init: %v", err)
	}
	if init3.Type != "init" || init3.Version != 2 || init3.Content != "hello world" {
		t.Fatalf("unexpected late-join init: %+v", init3)
	}
}
