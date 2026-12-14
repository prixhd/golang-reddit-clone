package post

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"math"
	"sort"
	"sync"
	"time"
)

var (
	ErrPostNotFound    = errors.New("post not found")
	ErrCommentNotFound = errors.New("comment not found")
	ErrForbidden       = errors.New("forbidden")
)

type Repository struct {
	mu    sync.RWMutex
	posts map[string]*Post
}

func NewRepository() *Repository {
	r := &Repository{posts: make(map[string]*Post)}
	r.seed()
	return r
}

func (r *Repository) seed() {
	alice := User{ID: "507f1f77bcf86cd799439011", Username: "alice"}
	bob := User{ID: "607f1f77bcf86cd799439021", Username: "bob"}

	t1, _ := time.Parse(time.RFC3339, "2026-11-02T10:00:00Z")
	t2, _ := time.Parse(time.RFC3339, "2026-11-02T11:30:00Z")

	linkPost := &Post{
		ID:               "507f1f77bcf86cd799439012",
		Title:            "The Go programming language",
		Category:         "programming",
		Type:             "link",
		URL:              "https://go.dev/",
		Author:           alice,
		Score:            1,
		Votes:            []Vote{{User: alice.ID, Vote: 1}},
		Comments:         []Comment{},
		Created:          t1,
		Views:            0,
		UpvotePercentage: 100,
	}

	textPost := &Post{
		ID:               "507f1f77bcf86cd799439022",
		Title:            "Favourite funny cat video?",
		Category:         "funny",
		Type:             "text",
		Text:             "Share your best cat video in the comments!",
		Author:           bob,
		Score:            1,
		Votes:            []Vote{{User: bob.ID, Vote: 1}},
		Comments:         []Comment{},
		Created:          t2,
		Views:            0,
		UpvotePercentage: 100,
	}

	r.posts[linkPost.ID] = linkPost
	r.posts[textPost.ID] = textPost
}

func (r *Repository) All() []*Post {
	r.mu.RLock()
	defer r.mu.RUnlock()

	out := make([]*Post, 0, len(r.posts))

	for _, p := range r.posts {
		out = append(out, p.clone())
	}

	sortPosts(out)

	return out
}

func (r *Repository) GetById(id string) (*Post, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	p, ok := r.posts[id]

	if !ok {
		return nil, false
	}
	p.Views++

	return p.clone(), true
}

func (r *Repository) ByCategory(category string) []*Post {
	r.mu.RLock()
	defer r.mu.RUnlock()

	out := make([]*Post, 0)
	for _, p := range r.posts {
		if p.Category == category {
			out = append(out, p.clone())
		}
	}
	sortPosts(out)
	return out
}

// ByAuthor возвращает посты пользователя с именем username.
func (r *Repository) ByAuthor(username string) []*Post {
	r.mu.RLock()
	defer r.mu.RUnlock()

	out := make([]*Post, 0)
	for _, p := range r.posts {
		if p.Author.Username == username {
			out = append(out, p.clone())
		}
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].Created.After(out[j].Created)
	})
	return out
}

// AddComment добавляет комментарий к посту и возвращает обновлённый пост.
// Второе значение false — поста с таким id нет.
func (r *Repository) AddComment(postID string, c Comment) (*Post, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	p, ok := r.posts[postID]
	if !ok {
		return nil, false
	}

	p.Comments = append(p.Comments, c)
	return p.clone(), true
}

// DeleteComment удаляет комментарий и возвращает копию обновлённого поста.
// Ошибки: ErrPostNotFound, ErrCommentNotFound, ErrForbidden.
// Удалять может автор комментария или автор поста.
func (r *Repository) DeleteComment(postID, commentID, actorID string) (*Post, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	p, ok := r.posts[postID]
	if !ok {
		return nil, ErrPostNotFound
	}

	idx := -1
	for i, c := range p.Comments {
		if c.ID == commentID {
			idx = i
			break
		}
	}
	if idx == -1 {
		return nil, ErrCommentNotFound
	}

	if p.Author.ID != actorID && p.Comments[idx].Author.ID != actorID {
		return nil, ErrForbidden
	}

	p.Comments = append(p.Comments[:idx], p.Comments[idx+1:]...)

	return p.clone(), nil
}

// DeletePost удаляет пост вместе с комментариями и голосами.
// Ошибки: ErrPostNotFound, ErrForbidden. Удалять может только автор поста.
func (r *Repository) DeletePost(postID, actorID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	p, ok := r.posts[postID]
	if !ok {
		return ErrPostNotFound
	}

	if p.Author.ID != actorID {
		return ErrForbidden
	}
	delete(r.posts, postID)

	return nil
}

// SetVote устанавливает голос пользователя: 1 (за), -1 (против) или 0 (снять).
// Возвращает копию обновлённого поста; ErrPostNotFound, если поста нет.
func (r *Repository) SetVote(postID, userID string, value int) (*Post, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	p, ok := r.posts[postID]
	if !ok {
		return nil, ErrPostNotFound
	}

	// Сначала убираем старый голос пользователя (если был) — так остаётся
	// не более одного голоса, а повтор того же значения ничего не накручивает.
	for i, v := range p.Votes {
		if v.User == userID {
			p.Votes = append(p.Votes[:i], p.Votes[i+1:]...)
			break
		}
	}

	// Голос 0 в Votes не хранится: unvote только удаляет запись.
	if value != 0 {
		p.Votes = append(p.Votes, Vote{User: userID, Vote: value})
	}

	p.Score = CalcScore(p.Votes)
	p.UpvotePercentage = CalcUpvotePercentage(p.Votes)

	return p.clone(), nil
}

func (p *Post) clone() *Post {
	return &Post{
		ID:               p.ID,
		Title:            p.Title,
		Category:         p.Category,
		Type:             p.Type,
		URL:              p.URL,
		Author:           p.Author,
		Score:            p.Score,
		Text:             p.Text,
		Votes:            append([]Vote{}, p.Votes...),
		Comments:         append([]Comment{}, p.Comments...),
		Created:          p.Created,
		Views:            p.Views,
		UpvotePercentage: p.UpvotePercentage,
	}
}

func sortPosts(s []*Post) {
	sort.Slice(s, func(i, j int) bool {
		if s[i].Score != s[j].Score {
			return s[i].Score > s[j].Score
		}
		return s[i].Created.After(s[j].Created)
	})
}

func (r *Repository) Create(p *Post) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.posts[p.ID] = p.clone()
}

func GenerateID() string {
	b := make([]byte, 12)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func CalcScore(votes []Vote) int {
	score := 0
	for _, v := range votes {
		score += v.Vote
	}
	return score
}

func CalcUpvotePercentage(votes []Vote) int {
	if len(votes) == 0 {
		return 0
	}

	up := 0
	for _, v := range votes {
		if v.Vote == 1 {
			up++
		}
	}

	return int(math.Floor(100.0 * float64(up) / float64(len(votes))))
}
