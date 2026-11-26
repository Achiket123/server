package models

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

// Type of position
// 				insert 				delete 					select
// 			line:2;index:4	start(line:2;index:3)	start:(line:2;index:4)
// 			 	word		end(line:3;index:4)		end(line:3;index:4)
//
