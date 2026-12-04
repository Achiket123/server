package models

import "time"

type Pos struct {
	Line  int `json:"line"`
	Index int `json:"index"`
}

type OperationModel struct {
	Insert *string `json:"insert"`
	Retain *int    `json:"retain"`
	Delete *int    `json:"delete"`
}

type StoredOp struct {
	UserID  int
	Version int
	Op      []OperationModel
}

// DocumentOperation persists one accepted and transformed OT operation per version.
type DocumentOperation struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	DocumentID uint      `gorm:"not null;uniqueIndex:idx_doc_version" json:"document_id"`
	Document   Document  `gorm:"foreignKey:DocumentID;constraint:OnDelete:CASCADE" json:"-"`
	Version    int       `gorm:"not null;uniqueIndex:idx_doc_version" json:"version"`
	UserID     uint      `gorm:"not null;index" json:"user_id"`
	OpJSON     string    `gorm:"type:text;not null" json:"op_json"`
	CreatedAt  time.Time `gorm:"not null" json:"created_at"`
}

// Type of position
// 				insert 				delete 					select
// 			line:2;index:4	start(line:2;index:3)	start:(line:2;index:4)
// 			 	word		end(line:3;index:4)		end(line:3;index:4)
//
