package auth

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"redditclone/internal/user"
	"regexp"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

var usernameRe = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type Claims struct {
	User user.User `json:"user"`
	jwt.RegisteredClaims
}

type Handler struct {
	Users     *user.Repository
	JWTSecret []byte
}

func NewHandler(users *user.Repository) *Handler {
	secret := os.Getenv("JWT_SECRET")

	if secret == "" {
		secret = "dev-secret-change-me"
		log.Println("failed: JWT_SECRET не задан, используется значение по умолчанию")
	}

	return &Handler{
		Users:     users,
		JWTSecret: []byte(secret),
	}
}

func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	creds, verrs, ok := h.decodeAndValidate(w, r)
	if !ok {
		return
	}

	if len(verrs) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity,
			map[string]any{"errors": verrs})
		return
	}

	u, err := h.Users.Create(creds.Username, creds.Password)
	if err != nil {
		if errors.Is(err, user.ErrUsernameTaken) {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
				"errors": []map[string]string{
					{"location": "body", "param": "username", "msg": "already exists"},
				},
			})
			return
		}
		log.Printf("create user: %v", err)
		writeJSON(w, http.StatusInternalServerError,
			map[string]string{"message": "internal error"})
		return
	}

	token, err := h.signToken(u)
	if err != nil {
		log.Printf("sign token: %v", err)
		writeJSON(w, http.StatusInternalServerError,
			map[string]string{"message": "internal error"})
		return
	}

	writeJSON(w, http.StatusCreated, map[string]string{"token": token})
}

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	creds, verrs, ok := h.decodeAndValidate(w, r)
	if !ok {
		return
	}

	if len(verrs) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity,
			map[string]any{"errors": verrs})
		return
	}

	u, hash, found := h.Users.FindByUsername(creds.Username)

	if !found {
		writeJSON(w, http.StatusUnauthorized,
			map[string]string{"message": "user not found"})
		return
	}

	if err := bcrypt.CompareHashAndPassword(hash, []byte(creds.Password)); err != nil {
		writeJSON(w, http.StatusUnauthorized,
			map[string]string{"message": "invalid password"})
		return
	}

	token, err := h.signToken(u)

	if err != nil {
		log.Printf("sign token: %v", err)
		writeJSON(w, http.StatusInternalServerError,
			map[string]string{"message": "internal error"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"token": token})

}

func (h *Handler) signToken(u *user.User) (string, error) {
	now := time.Now()
	claims := &Claims{
		User: *u,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(7 * 24 * time.Hour)),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).
		SignedString(h.JWTSecret)
}

type validationError struct {
	Location string `json:"location"`
	Param    string `json:"param"`
	Msg      string `json:"msg"`
}

func (h *Handler) decodeAndValidate(
	w http.ResponseWriter, r *http.Request,
) (*credentials, []validationError, bool) {

	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	var c credentials
	if err := dec.Decode(&c); err != nil {
		writeJSON(w, http.StatusBadRequest,
			map[string]string{"message": "bad request"})
		return nil, nil, false
	}

	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeJSON(w, http.StatusBadRequest,
			map[string]string{"message": "bad request"})
		return nil, nil, false
	}

	var verrs []validationError

	switch {
	case c.Username == "":
		verrs = append(verrs, validationError{"body", "username", "is required"})
	case len(c.Username) > 32:
		verrs = append(verrs, validationError{"body", "username", "must be at most 32 characters long"})
	case !usernameRe.MatchString(c.Username):
		verrs = append(verrs, validationError{"body", "username", "must contain only letters, digits, underscores and hyphens"})
	}

	switch {
	case c.Password == "":
		verrs = append(verrs, validationError{"body", "password", "is required"})
	case len(c.Password) < 8:
		verrs = append(verrs, validationError{"body", "password", "must be at least 8 characters long"})
	case len(c.Password) > 72:
		verrs = append(verrs, validationError{"body", "password", "must be at most 72 characters long"})
	}

	return &c, verrs, true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("json encode: %v", err)
	}
}
