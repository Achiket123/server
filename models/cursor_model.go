package models

import "math/rand/v2"

type CursorModel struct {
	ID         int  `json:"id"`
	UserID     int  `json:"user_id"`
	DocumentID int  `json:"document_id"`
	Postion    Pos  `json:"pos"`
	Active     bool `json:"active"`
}

func NewCursor(UserID, DocumentID int) *CursorModel {
	return &CursorModel{
		ID:         rand.IntN(100000000),
		UserID:     UserID,
		DocumentID: DocumentID,
		Postion: Pos{
			Line: 0, Index: 0,
		},
		Active: false,
	}
}
