package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"redditclone/internal/auth"
	"redditclone/internal/user"
)

const testSecret = "test-secret"

// newTestRouter поднимает настоящий роутер с чистым хранилищем в памяти.
// Секрет JWT фиксируем, чтобы тесты могли сами подписывать токены.
func newTestRouter(t *testing.T) http.Handler {
	t.Helper()
	t.Setenv("JWT_SECRET", testSecret)
	return newRouter()
}

// do выполняет запрос без сети. body может быть строкой (сырой JSON),
// любым значением (кодируется в JSON) или nil.
func do(t *testing.T, h http.Handler, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()

	var buf bytes.Buffer
	switch b := body.(type) {
	case nil:
	case string:
		buf.WriteString(b)
	default:
		if err := json.NewEncoder(&buf).Encode(b); err != nil {
			t.Fatal(err)
		}
	}

	req := httptest.NewRequest(method, path, &buf)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// decode разбирает тело ответа в v.
func decode(t *testing.T, rec *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
}

// register регистрирует пользователя и возвращает его JWT.
func register(t *testing.T, h http.Handler, name string) string {
	t.Helper()
	rec := do(t, h, "POST", "/api/register", "",
		map[string]string{"username": name, "password": "password123"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("register %s: status %d, body %s", name, rec.Code, rec.Body)
	}
	var resp struct{ Token string }
	decode(t, rec, &resp)
	return resp.Token
}

// postView — часть ответа API, которая нужна тестам.
type postView struct {
	ID               string `json:"id"`
	Score            int    `json:"score"`
	UpvotePercentage int    `json:"upvotePercentage"`
	Votes            []struct {
		User string `json:"user"`
		Vote int    `json:"vote"`
	} `json:"votes"`
	Comments []struct {
		ID   string `json:"id"`
		Body string `json:"body"`
	} `json:"comments"`
}

// createPost создаёт текстовый пост от имени владельца токена.
func createPost(t *testing.T, h http.Handler, token string) postView {
	t.Helper()
	rec := do(t, h, "POST", "/api/posts", token, map[string]string{
		"title": "hello", "category": "music", "type": "text", "text": "some text",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create post: status %d, body %s", rec.Code, rec.Body)
	}
	var p postView
	decode(t, rec, &p)
	return p
}

func TestCommentsTwoUsers(t *testing.T) {
	h := newTestRouter(t)
	alice := register(t, h, "alice")
	bob := register(t, h, "bob")
	carol := register(t, h, "carol")
	p := createPost(t, h, alice)

	// bob комментирует чужой пост: 201, в ответе полный пост, текст — в поле body.
	rec := do(t, h, "POST", "/api/post/"+p.ID, bob, map[string]string{"comment": "nice"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("add comment: status %d, body %s", rec.Code, rec.Body)
	}
	var withComment postView
	decode(t, rec, &withComment)
	if len(withComment.Comments) != 1 || withComment.Comments[0].Body != "nice" {
		t.Fatalf("comments = %+v", withComment.Comments)
	}
	commentPath := "/api/post/" + p.ID + "/" + withComment.Comments[0].ID

	// carol не автор ни комментария, ни поста: 401, комментарий остаётся.
	if rec := do(t, h, "DELETE", commentPath, carol, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("carol delete: status %d, want 401", rec.Code)
	}

	// alice (автор поста) удаляет: 200 и пост без комментариев.
	rec = do(t, h, "DELETE", commentPath, alice, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("alice delete: status %d, body %s", rec.Code, rec.Body)
	}
	var after postView
	decode(t, rec, &after)
	if len(after.Comments) != 0 {
		t.Fatalf("comments after delete = %+v", after.Comments)
	}
}

func TestVotesOverHTTP(t *testing.T) {
	h := newTestRouter(t)
	alice := register(t, h, "alice")
	bob := register(t, h, "bob")
	p := createPost(t, h, alice) // голос автора +1: score 1, 100%

	steps := []struct {
		path      string
		wantScore int
		wantPct   int
	}{
		{"/upvote", 2, 100},
		{"/upvote", 2, 100}, // повтор не накручивает
		{"/downvote", 0, 50},
		{"/unvote", 1, 100},
		{"/unvote", 1, 100}, // повтор ничего не ломает
	}
	for _, s := range steps {
		rec := do(t, h, "GET", "/api/post/"+p.ID+s.path, bob, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d, body %s", s.path, rec.Code, rec.Body)
		}
		var got postView
		decode(t, rec, &got)
		if got.Score != s.wantScore || got.UpvotePercentage != s.wantPct {
			t.Fatalf("%s: score=%d pct=%d, want %d/%d",
				s.path, got.Score, got.UpvotePercentage, s.wantScore, s.wantPct)
		}
	}
}

func TestDeletePostOverHTTP(t *testing.T) {
	h := newTestRouter(t)
	alice := register(t, h, "alice")
	bob := register(t, h, "bob")
	p := createPost(t, h, alice)

	//  bob удаляет чужой пост (DELETE /api/post/<id>) — ждём 401, пост остался;
	if rec := do(t, h, "DELETE", "/api/post/"+p.ID, bob, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("bob delete: status %d, want 401", rec.Code)
	}

	rec := do(t, h, "GET", "/api/post/"+p.ID, bob, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("after error, post must be stay %s: status %d, body %s", p.ID, rec.Code, rec.Body)
	}

	// alice удаляет свой — ждём 200 и тело {"message":"success"};
	rec = do(t, h, "DELETE", "/api/post/"+p.ID, alice, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("alice delete: status %d, want 200", rec.Code)
	}
	var m map[string]string
	decode(t, rec, &m)
	if m["message"] != "success" {
		t.Fatalf("alice delete: body %s, want {\"message\":\"success\"}", rec.Body)
	}
	// GET /api/post/<id> после удаления — ждём 404.
	rec = do(t, h, "GET", "/api/post/"+p.ID, alice, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("after delete, post was not stay %s: status %d, body %s", p.ID, rec.Code, rec.Body)
	}
}

func TestUserPostsOverHTTP(t *testing.T) {
	h := newTestRouter(t)
	alice := register(t, h, "alice")
	register(t, h, "dave") // существует, но постов нет (у сид-пользователей посты есть)
	created := createPost(t, h, alice)

	var list []postView

	// У alice один сид-пост плюс только что созданный; новые идут первыми.
	rec := do(t, h, "GET", "/api/user/alice", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("alice: status %d", rec.Code)
	}
	decode(t, rec, &list)
	if len(list) != 2 || list[0].ID != created.ID {
		t.Fatalf("alice posts = %+v, want 2 with the new one first", list)
	}

	// пользователь есть, постов нет: 200 и [] (не null)
	rec = do(t, h, "GET", "/api/user/dave", "", nil)
	if rec.Code != http.StatusOK || bytes.TrimSpace(rec.Body.Bytes())[0] != '[' ||
		string(bytes.TrimSpace(rec.Body.Bytes())) != "[]" {
		t.Fatalf("dave: status %d, body %s", rec.Code, rec.Body)
	}

	// пользователя нет: 404
	if rec := do(t, h, "GET", "/api/user/nobody", "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("nobody: status %d, want 404", rec.Code)
	}
}

func TestUnknownIDs(t *testing.T) {
	h := newTestRouter(t)
	tok := register(t, h, "alice")

	tests := []struct {
		name, method, path string
		body               any
	}{
		{"get", "GET", "/api/post/nope", nil},
		{"comment", "POST", "/api/post/nope", map[string]string{"comment": "hi"}},
		{"upvote", "GET", "/api/post/nope/upvote", nil},
		{"downvote", "GET", "/api/post/nope/downvote", nil},
		{"unvote", "GET", "/api/post/nope/unvote", nil},
		{"delete post", "DELETE", "/api/post/nope", nil},
		{"delete comment", "DELETE", "/api/post/nope/nope", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := do(t, h, tc.method, tc.path, tok, tc.body)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("status %d, want 404, body %s", rec.Code, rec.Body)
			}
		})
	}

	// существующий пост, несуществующий комментарий
	p := createPost(t, h, tok)
	if rec := do(t, h, "DELETE", "/api/post/"+p.ID+"/nope", tok, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown comment: status %d, want 404", rec.Code)
	}
}

func TestInvalidRequests(t *testing.T) {
	h := newTestRouter(t)
	tok := register(t, h, "alice")
	p := createPost(t, h, tok)

	tests := []struct {
		name, path, body string
		want             int
	}{
		{"битый JSON", "/api/post/" + p.ID, `{"comment":`, http.StatusBadRequest},
		{"два JSON подряд", "/api/post/" + p.ID, `{"comment":"a"}{"comment":"b"}`, http.StatusBadRequest},
		{"пустой комментарий", "/api/post/" + p.ID, `{"comment":""}`, http.StatusUnprocessableEntity},
		{"комментарий из пробелов", "/api/post/" + p.ID, `{"comment":"   "}`, http.StatusUnprocessableEntity},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := do(t, h, "POST", tc.path, tok, tc.body)
			if rec.Code != tc.want {
				t.Fatalf("status %d, want %d, body %s", rec.Code, tc.want, rec.Body)
			}
		})
	}
}

func TestAuthRequired(t *testing.T) {
	h := newTestRouter(t)
	alice := register(t, h, "alice")
	p := createPost(t, h, alice)

	signed := func(exp time.Time, secret string) string {
		claims := &auth.Claims{
			User: user.User{ID: "x", Username: "mallory"},
			RegisteredClaims: jwt.RegisteredClaims{
				IssuedAt:  jwt.NewNumericDate(exp.Add(-time.Hour)),
				ExpiresAt: jwt.NewNumericDate(exp),
			},
		}
		s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}

	tests := []struct{ name, token string }{
		{"без токена", ""},
		{"мусор вместо токена", "not-a-jwt"},
		{"просроченный JWT", signed(time.Now().Add(-time.Minute), testSecret)},
		{"подпись чужим секретом", signed(time.Now().Add(time.Hour), "other-secret")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Защищённые маршруты: создание поста, комментарий, голос, удаление.
			for _, r := range []struct{ method, path string }{
				{"POST", "/api/posts"},
				{"POST", "/api/post/" + p.ID},
				{"GET", "/api/post/" + p.ID + "/upvote"},
				{"DELETE", "/api/post/" + p.ID},
			} {
				rec := do(t, h, r.method, r.path, tc.token, `{}`)
				if rec.Code != http.StatusUnauthorized {
					t.Errorf("%s %s: status %d, want 401", r.method, r.path, rec.Code)
				}
			}
		})
	}

	// Публичное чтение остаётся открытым.
	if rec := do(t, h, "GET", "/api/post/"+p.ID, "", nil); rec.Code != http.StatusOK {
		t.Fatalf("public read: status %d", rec.Code)
	}
}
