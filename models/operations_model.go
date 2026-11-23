package models

type Pos struct {
	Line  int `json:"line"`
	Index int `json:"index"`
}

type OperationModel struct {
	Type  string `json:"type"`
	Data  string `json:"data"`
	Start Pos    `json:"Start"`
	End   Pos    `json:"End"`
	CursorModel 
}

// Type of position
// 				insert 				delete 					select
// 			line:2;index:4	start(line:2;index:3)	start:(line:2;index:4)
// 			 	word		end(line:3;index:4)		end(line:3;index:4)
//
