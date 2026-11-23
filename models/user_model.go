package models

import "math/rand/v2"

type UserModel struct {
	ID              int
	Name            string
	CurrentDocument int
}

func NewUser(name string) *UserModel {
	return &UserModel{
		ID:   rand.IntN(1000000000),
		Name: name,
	}
}
