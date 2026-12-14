package handler

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"redditclone/internal/auth"
	"redditclone/internal/post"
	"redditclone/internal/user"
	"strings"
	"time"
	"unicode/utf8"
)

type createPostReq struct {
	Title    string `json:"title"`
	Category string `json:"category"`
	Type     string `json:"type"`
	URL      string `json:"url"`
	Text     string `json:"text"`
}

type verr struct {
	Location string `json:"location"`
	Param    string `json:"param"`
	Msg      string `json:"msg"`
}

type PostHandler struct {
	Repo  *post.Repository
	Users *user.Repository
}

func NewPostHandler(repo *post.Repository, users *user.Repository) *PostHandler {
	return &PostHandler{Repo: repo, Users: users}
}

// ListByUser — GET /api/user/{username}: посты пользователя (не профиль!).
// 404, если пользователя нет; [] — если пользователь есть, но постов нет.
func (h *PostHandler) ListByUser(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("username")
	username, _, found := h.Users.FindByUsername(name)

	if !found {
		writeJSON(w, http.StatusNotFound, map[string]string{
			"message": "user not found",
		})
		return
	}

	writeJSON(w, http.StatusOK, h.Repo.ByAuthor(username.Username))
}

func (h *PostHandler) List(w http.ResponseWriter, r *http.Request) {
	posts := h.Repo.All()
	writeJSON(w, http.StatusOK, posts)
}

func (h *PostHandler) Get(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("postId")

	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"message": "invalid post id",
		})
		return
	}

	p, ok := h.Repo.GetById(id)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{
			"message": "post not found",
		})
		return
	}

	writeJSON(w, http.StatusOK, p)
}

func (h *PostHandler) ListByCategory(w http.ResponseWriter, r *http.Request) {
	category := r.PathValue("category")
	posts := h.Repo.ByCategory(category)
	writeJSON(w, http.StatusOK, posts)
}

func (h *PostHandler) Create(w http.ResponseWriter, r *http.Request) {
	author := auth.UserFromContext(r.Context())

	if author == nil {
		writeJSON(w, http.StatusUnauthorized,
			map[string]string{"message": "unauthorized"})
		return
	}

	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	var req createPostReq
	if err := dec.Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest,
			map[string]string{"message": "bad request"})
		return
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeJSON(w, http.StatusBadRequest,
			map[string]string{"message": "bad request"})
		return
	}

	var errs []verr

	switch {
	case req.Title == "":
		errs = append(errs, verr{"body", "title", "is required"})
	case len(req.Title) > 100:
		errs = append(errs, verr{"body", "title", "must be at most 100 characters long"})
	case req.Title != strings.TrimSpace(req.Title):
		errs = append(errs, verr{"body", "title", "must not start or end with whitespace"})
	}

	if req.Category == "" {
		errs = append(errs, verr{"body", "category", "is required"})
	}

	switch req.Type {
	case "text":
		if len(req.Text) < 4 {
			errs = append(errs, verr{"body", "text", "must be at least 4 characters long"})
		}
	case "link":
		if req.URL == "" {
			errs = append(errs, verr{"body", "url", "is required"})
		} else if _, err := url.ParseRequestURI(req.URL); err != nil {
			errs = append(errs, verr{"body", "url", "must be a valid URI"})
		}
	case "":
		errs = append(errs, verr{"body", "type", "is required"})
	default:
		errs = append(errs, verr{"body", "type", "must be link or text"})
	}

	if len(errs) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity,
			map[string]any{"errors": errs})
		return
	}

	// 4. Формирование поста.
	votes := []post.Vote{{User: author.ID, Vote: 1}}

	p := &post.Post{
		ID:               post.GenerateID(),
		Title:            req.Title,
		Category:         req.Category,
		Type:             req.Type,
		URL:              req.URL,
		Text:             req.Text,
		Author:           post.User{ID: author.ID, Username: author.Username},
		Score:            post.CalcScore(votes),
		Votes:            votes,
		Comments:         []post.Comment{},
		Created:          time.Now().UTC(),
		Views:            0,
		UpvotePercentage: post.CalcUpvotePercentage(votes),
	}

	h.Repo.Create(p)
	writeJSON(w, http.StatusCreated, p)
}

type createCommentReq struct {
	Comment string `json:"comment"`
}

// AddComment — POST /api/post/{postId}. Автор берётся из JWT, не из тела.
// Ответ — полный обновлённый пост (201), текст комментария в нём называется body.
func (h *PostHandler) AddComment(w http.ResponseWriter, r *http.Request) {
	author := auth.UserFromContext(r.Context())
	if author == nil {
		writeJSON(w, http.StatusUnauthorized,
			map[string]string{"message": "unauthorized"})
		return
	}

	var req createCommentReq
	if !decodeJSON(w, r, &req) {
		return
	}

	// Считаем символы (руны), а не байты: кириллица занимает 2 байта на символ.
	switch n := utf8.RuneCountInString(strings.TrimSpace(req.Comment)); {
	case n == 0:
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"errors": []verr{{"body", "comment", "is required"}},
		})
		return
	case utf8.RuneCountInString(req.Comment) > 2000:
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"errors": []verr{{"body", "comment", "must be at most 2000 characters long"}},
		})
		return
	}

	c := post.Comment{
		ID:      post.GenerateID(),
		Author:  post.User{ID: author.ID, Username: author.Username},
		Body:    req.Comment,
		Created: time.Now().UTC(),
	}

	p, ok := h.Repo.AddComment(r.PathValue("postId"), c)
	if !ok {
		writeJSON(w, http.StatusNotFound,
			map[string]string{"message": "post not found"})
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

// DeleteComment — DELETE /api/post/{postId}/{commentId}. Ответ — полный пост (200).
// По контракту нехватка прав — это 401, а не 403.
func (h *PostHandler) DeleteComment(w http.ResponseWriter, r *http.Request) {
	actor := auth.UserFromContext(r.Context())
	if actor == nil {
		writeJSON(w, http.StatusUnauthorized,
			map[string]string{"message": "unauthorized"})
		return
	}

	p, err := h.Repo.DeleteComment(
		r.PathValue("postId"), r.PathValue("commentId"), actor.ID)
	switch {
	case errors.Is(err, post.ErrPostNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "post not found"})
	case errors.Is(err, post.ErrCommentNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "comment not found"})
	case errors.Is(err, post.ErrForbidden):
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "unauthorized"})
	case err != nil:
		log.Printf("delete comment: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "internal error"})
	default:
		writeJSON(w, http.StatusOK, p)
	}
}

// DeletePost — DELETE /api/post/{postId}. Успех: 200 {"message":"success"}.
// По контракту нехватка прав — это 401, а не 403.
func (h *PostHandler) DeletePost(w http.ResponseWriter, r *http.Request) {
	actor := auth.UserFromContext(r.Context())
	if actor == nil {
		writeJSON(w, http.StatusUnauthorized,
			map[string]string{"message": "unauthorized"})
		return
	}

	err := h.Repo.DeletePost(r.PathValue("postId"), actor.ID)
	switch {
	case errors.Is(err, post.ErrPostNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "post not found"})
	case errors.Is(err, post.ErrForbidden):
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "unauthorized"})
	case err != nil:
		log.Printf("delete post: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "internal error"})
	default:
		writeJSON(w, http.StatusOK, map[string]string{"message": "success"})
	}
}

// Голосование: GET меняет данные только ради совместимости с готовым фронтендом.
func (h *PostHandler) Upvote(w http.ResponseWriter, r *http.Request)   { h.vote(w, r, 1) }
func (h *PostHandler) Downvote(w http.ResponseWriter, r *http.Request) { h.vote(w, r, -1) }
func (h *PostHandler) Unvote(w http.ResponseWriter, r *http.Request)   { h.vote(w, r, 0) }

// vote: value 1 — за, -1 — против, 0 — снять голос.
func (h *PostHandler) vote(w http.ResponseWriter, r *http.Request, value int) {
	voter := auth.UserFromContext(r.Context())
	if voter == nil {
		writeJSON(w, http.StatusUnauthorized,
			map[string]string{"message": "unauthorized"})
		return
	}

	p, err := h.Repo.SetVote(r.PathValue("postId"), voter.ID, value)
	switch {
	case errors.Is(err, post.ErrPostNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "post not found"})
	case err != nil:
		log.Printf("vote: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "internal error"})
	default:
		writeJSON(w, http.StatusOK, p)
	}
}

// decodeJSON читает ровно один JSON-объект; при ошибке сам пишет 400.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(dst); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "bad request"})
		return false
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "bad request"})
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("json encode: %v", err)
	}
}
