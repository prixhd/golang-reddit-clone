package post

import (
	"encoding/json"
	"errors"
	"sync"
	"testing"
)

const seedPostID = "507f1f77bcf86cd799439012"

// Читатели кодируют пост в JSON (как делает хендлер), пока писатели
// добавляют комментарии. Запускать: go test -race ./internal/post/
func TestConcurrentGetAndAddComment(t *testing.T) {
	repo := NewRepository()

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				repo.AddComment(seedPostID, Comment{ID: GenerateID(), Body: "hi"})
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				p, ok := repo.GetById(seedPostID)
				if !ok {
					t.Error("post not found")
					return
				}
				if _, err := json.Marshal(p); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestDeleteComment(t *testing.T) {
	const (
		aliceID = "alice-id" // автор поста
		bobID   = "bob-id"   // автор комментария
		carolID = "carol-id" // посторонний
	)

	// setup создаёт чистый репозиторий: пост alice с одним комментарием bob.
	setup := func(t *testing.T) (*Repository, string, string) {
		t.Helper()
		repo := NewRepository()
		p := &Post{
			ID:       "post-1",
			Title:    "t",
			Category: "c",
			Type:     "text",
			Text:     "text",
			Author:   User{ID: aliceID, Username: "alice"},
			Votes:    []Vote{},
			Comments: []Comment{},
		}
		repo.Create(p)
		withComment, ok := repo.AddComment(p.ID, Comment{
			ID:     "comment-1",
			Author: User{ID: bobID, Username: "bob"},
			Body:   "hi",
		})
		if !ok {
			t.Fatal("setup: post not found")
		}
		return repo, withComment.ID, withComment.Comments[0].ID
	}

	tests := []struct {
		name      string
		actorID   string
		postID    string
		commentID string
		wantErr   error
	}{
		{"чужой не может удалить", carolID, "post-1", "comment-1", ErrForbidden},
		{"автор комментария может", bobID, "post-1", "comment-1", nil},
		{"автор поста может", aliceID, "post-1", "comment-1", nil},
		{"комментария нет", bobID, "post-1", "no-such-comment", ErrCommentNotFound},
		{"поста нет", bobID, "no-such-post", "comment-1", ErrPostNotFound},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo, _, _ := setup(t)

			p, err := repo.DeleteComment(tc.postID, tc.commentID, tc.actorID)

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr == nil && len(p.Comments) != 0 {
				t.Fatalf("comments left: %d, want 0", len(p.Comments))
			}
		})
	}
}

func TestDeletePost(t *testing.T) {
	const (
		aliceID = "alice-id" // автор поста
		bobID   = "bob-id"   // посторонний
	)

	tests := []struct {
		name    string
		actorID string
		postID  string
		wantErr error
	}{
		{"чужой не может удалить", bobID, "post-1", ErrForbidden},
		{"автор может удалить", aliceID, "post-1", nil},
		{"поста нет", aliceID, "no-such-post", ErrPostNotFound},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := NewRepository()
			repo.Create(&Post{
				ID:       "post-1",
				Title:    "t",
				Category: "c",
				Type:     "text",
				Text:     "text",
				Author:   User{ID: aliceID, Username: "alice"},
				Votes:    []Vote{},
				Comments: []Comment{},
			})

			err := repo.DeletePost(tc.postID, tc.actorID)

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}

			// После успешного удаления поста быть не должно, после отказа — остаться.
			_, found := repo.GetById("post-1")
			if wantFound := tc.wantErr != nil; found != wantFound {
				t.Fatalf("post found = %v, want %v", found, wantFound)
			}
		})
	}
}

func TestSetVote(t *testing.T) {
	const (
		aliceID = "alice-id" // автор поста, голос +1 есть с самого начала
		bobID   = "bob-id"
	)

	newRepo := func() *Repository {
		repo := NewRepository()
		votes := []Vote{{User: aliceID, Vote: 1}}
		repo.Create(&Post{
			ID:               "post-1",
			Title:            "t",
			Category:         "c",
			Type:             "text",
			Text:             "text",
			Author:           User{ID: aliceID, Username: "alice"},
			Votes:            votes,
			Comments:         []Comment{},
			Score:            CalcScore(votes),
			UpvotePercentage: CalcUpvotePercentage(votes),
		})
		return repo
	}

	type step struct {
		user  string
		value int
	}
	tests := []struct {
		name      string
		steps     []step
		wantVotes int
		wantScore int
		wantPct   int
	}{
		{"новый upvote от bob", []step{{bobID, 1}}, 2, 2, 100},
		{"повторный upvote не накручивает", []step{{bobID, 1}, {bobID, 1}}, 2, 2, 100},
		{"downvote от bob", []step{{bobID, -1}}, 2, 0, 50},
		{"upvote заменяется на downvote", []step{{bobID, 1}, {bobID, -1}}, 2, 0, 50},
		{"downvote заменяется на upvote", []step{{bobID, -1}, {bobID, 1}}, 2, 2, 100},
		{"unvote удаляет голос", []step{{bobID, 1}, {bobID, 0}}, 1, 1, 100},
		{"unvote без голоса ничего не меняет", []step{{bobID, 0}}, 1, 1, 100},
		{"автор снимает свой голос", []step{{aliceID, 0}}, 0, 0, 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := newRepo()

			var p *Post
			for _, s := range tc.steps {
				var err error
				p, err = repo.SetVote("post-1", s.user, s.value)
				if err != nil {
					t.Fatal(err)
				}
			}

			if len(p.Votes) != tc.wantVotes {
				t.Errorf("votes = %d, want %d", len(p.Votes), tc.wantVotes)
			}
			if p.Score != tc.wantScore {
				t.Errorf("score = %d, want %d", p.Score, tc.wantScore)
			}
			if p.UpvotePercentage != tc.wantPct {
				t.Errorf("upvotePercentage = %d, want %d", p.UpvotePercentage, tc.wantPct)
			}
			for _, v := range p.Votes {
				if v.Vote == 0 {
					t.Errorf("в Votes не должно быть голоса 0: %+v", v)
				}
			}
		})
	}

	t.Run("поста нет", func(t *testing.T) {
		_, err := newRepo().SetVote("no-such-post", bobID, 1)
		if !errors.Is(err, ErrPostNotFound) {
			t.Fatalf("err = %v, want ErrPostNotFound", err)
		}
	})
}
