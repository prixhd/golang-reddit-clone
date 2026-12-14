package user

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"sync"

	"golang.org/x/crypto/bcrypt"
)

var ErrUsernameTaken = errors.New("username already exists")

type record struct {
	ID           string
	Username     string
	PasswordHash []byte
}

type Repository struct {
	mu     sync.RWMutex
	users  map[string]*record
	byName map[string]string
}

func NewRepository() *Repository {
	return &Repository{
		users:  make(map[string]*record),
		byName: make(map[string]string),
	}
}

func generateID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (r *Repository) Create(username, password string) (*User, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	lower := strings.ToLower(username)
	if _, exists := r.byName[lower]; exists {
		return nil, ErrUsernameTaken
	}

	id := generateID()
	rec := &record{
		ID:           id,
		Username:     username,
		PasswordHash: hash,
	}
	r.users[id] = rec
	r.byName[lower] = id

	return &User{ID: id, Username: username}, nil
}

func (r *Repository) FindByUsername(username string) (*User, []byte, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	lower := strings.ToLower(username)
	id, ok := r.byName[lower]
	if !ok {
		return nil, nil, false
	}
	rec := r.users[id]
	return &User{ID: rec.ID, Username: rec.Username}, rec.PasswordHash, true
}
