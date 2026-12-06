package service

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"auth/internal/domain"
	"auth/internal/security"

	"golang.org/x/time/rate"
)

var (
	ErrInvalidRegistration = errors.New("invalid username or password format")
	ErrInvalidCredentials  = errors.New("invalid username or password")
	ErrOverloaded          = errors.New("too many authentication attempts; retry later")
)

const (
	maxRawUsernameBytes = 512
	maxPasswordBytes    = 512
	maxConcurrent       = 2
	attemptsPerSecond   = 10
	attemptBurst        = 10
)

type Auth struct {
	accounts  domain.AccountRepository
	issuer    *security.TokenIssuer
	dummyHash string
	slots     chan struct{}
	limiter   *rate.Limiter
}

func NewAuth(accounts domain.AccountRepository, issuer *security.TokenIssuer) (*Auth, error) {
	// Unknown accounts still go through one password verification.
	dummyHash, err := security.HashPassword("unused placeholder")
	if err != nil {
		return nil, err
	}
	return &Auth{
		accounts:  accounts,
		issuer:    issuer,
		dummyHash: dummyHash,
		slots:     make(chan struct{}, maxConcurrent),
		limiter:   rate.NewLimiter(rate.Every(time.Second/attemptsPerSecond), attemptBurst),
	}, nil
}

func (s *Auth) Register(ctx context.Context, username, password string) (domain.Account, error) {
	username, ok := normalizeUsername(username)
	if !ok || !validPassword(password) {
		return domain.Account{}, ErrInvalidRegistration
	}
	if err := s.beginAttempt(ctx); err != nil {
		return domain.Account{}, err
	}
	defer func() { <-s.slots }()

	hash, err := security.HashPassword(password)
	if err != nil {
		return domain.Account{}, err
	}
	if err := ctx.Err(); err != nil {
		return domain.Account{}, err
	}
	return s.accounts.Create(ctx, username, hash)
}

func (s *Auth) Login(ctx context.Context, username, password string) (string, error) {
	username, ok := normalizeUsername(username)
	if !ok || !validPassword(password) {
		return "", ErrInvalidCredentials
	}
	if err := s.beginAttempt(ctx); err != nil {
		return "", err
	}
	defer func() { <-s.slots }()

	account, err := s.accounts.FindByUsername(ctx, username)
	missing := errors.Is(err, domain.ErrAccountNotFound)
	if err != nil && !missing {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	hash := account.PasswordHash
	if missing {
		hash = s.dummyHash
	}
	matches, err := security.VerifyPassword(password, hash)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if missing || !matches {
		return "", ErrInvalidCredentials
	}
	return s.issuer.Issue(account.ID)
}

func (s *Auth) beginAttempt(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// Reject overload immediately; never queue unbounded password work.
	select {
	case s.slots <- struct{}{}:
		if s.limiter.Allow() {
			return nil
		}
		<-s.slots
	default:
	}
	return ErrOverloaded
}

func normalizeUsername(username string) (string, bool) {
	if len(username) > maxRawUsernameBytes {
		return "", false
	}
	username = strings.TrimSpace(username)
	if len(username) < 3 || len(username) > 64 {
		return "", false
	}
	var normalized strings.Builder
	normalized.Grow(len(username))
	for i := 0; i < len(username); i++ {
		ch := username[i]
		switch {
		case ch >= 'A' && ch <= 'Z':
			ch += 'a' - 'A'
		case ch >= 'a' && ch <= 'z', ch >= '0' && ch <= '9', ch == '.', ch == '_', ch == '-':
		default:
			return "", false
		}
		normalized.WriteByte(ch)
	}
	return normalized.String(), true
}

func validPassword(password string) bool {
	if len(password) > maxPasswordBytes || !utf8.ValidString(password) {
		return false
	}
	length := utf8.RuneCountInString(password)
	return length >= 12 && length <= 128
}
