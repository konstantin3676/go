package domain

import (
	"context"
	"errors"
	"time"
)

var (
	ErrUsernameTaken   = errors.New("username is already registered")
	ErrAccountNotFound = errors.New("account not found")
)

type Account struct {
	ID           string
	Username     string
	PasswordHash string
	CreatedAt    time.Time
}

type AccountRepository interface {
	Create(ctx context.Context, username, passwordHash string) (Account, error)
	FindByUsername(ctx context.Context, username string) (Account, error)
}
