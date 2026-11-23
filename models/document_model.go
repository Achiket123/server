package models

import "math/rand/v2"

type DocumentModel struct {
	UserID  int 
	ID      int
	Content []string
}

func CreateDocument(UserID int) *DocumentModel {
	return &DocumentModel{
		UserID:  UserID,
		ID:      rand.IntN(10000000),
		Content: make([]string, 0),
	}

}
