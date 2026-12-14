package main

import (
	"log"
	"net/http"
	"time"

	"redditclone/internal/auth"
	"redditclone/internal/handler"
	"redditclone/internal/post"
	"redditclone/internal/user"
)

func main() {
	if err := run(); err != nil {
		log.Fatal("Ошибка запуска сервера: ", err)
	}
}

func run() error {
	log.Println("server listening on http://localhost:8080")
	return http.ListenAndServe(":8080", loggingMiddleware(newRouter()))
}

// newRouter собирает зависимости и все маршруты. Вынесен из run(),
// чтобы тесты могли поднять тот же роутер через httptest без порта.
func newRouter() http.Handler {
	postRepo := post.NewRepository()
	userRepo := user.NewRepository()

	postH := handler.NewPostHandler(postRepo, userRepo)
	authH := auth.NewHandler(userRepo)

	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/posts", postH.List)
	mux.HandleFunc("GET /api/posts/{$}", postH.List)
	mux.HandleFunc("GET /api/posts/{category}", postH.ListByCategory)
	mux.HandleFunc("GET /api/post/{postId}", postH.Get)
	mux.HandleFunc("GET /api/user/{username}", postH.ListByUser)

	mux.Handle("POST /api/posts",
		authH.AuthMiddleware(http.HandlerFunc(postH.Create)))
	mux.Handle("POST /api/post/{postId}",
		authH.AuthMiddleware(http.HandlerFunc(postH.AddComment)))
	mux.Handle("GET /api/post/{postId}/upvote",
		authH.AuthMiddleware(http.HandlerFunc(postH.Upvote)))
	mux.Handle("GET /api/post/{postId}/downvote",
		authH.AuthMiddleware(http.HandlerFunc(postH.Downvote)))
	mux.Handle("GET /api/post/{postId}/unvote",
		authH.AuthMiddleware(http.HandlerFunc(postH.Unvote)))
	mux.Handle("DELETE /api/post/{postId}",
		authH.AuthMiddleware(http.HandlerFunc(postH.DeletePost)))
	mux.Handle("DELETE /api/post/{postId}/{commentId}",
		authH.AuthMiddleware(http.HandlerFunc(postH.DeleteComment)))
	mux.HandleFunc("POST /api/register", authH.Register)
	mux.HandleFunc("POST /api/login", authH.Login)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"not found"}`))
	})

	//  Статика
	staticFS := http.StripPrefix("/static/", http.FileServer(http.Dir("./static")))
	mux.Handle("/static/", staticFS)

	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "./static/html/favicon.ico")
	})
	mux.HandleFunc("/manifest.json", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "./static/html/manifest.json")
	})

	//  SPA-fallback
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "./static/html/index.html")
	})

	return mux
}

func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start))
	})
}
