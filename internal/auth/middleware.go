package auth

import (
	"context"
	"net/http"
	"strings"

	"github.com/golang-jwt/jwt/v5"

	"redditclone/internal/user"
)

type contextKey string

const UserKey contextKey = "user"

func (h *Handler) AuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 1 - Извлекаем токен
		parts := strings.Fields(r.Header.Get("Authorization"))
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			writeJSON(w, http.StatusUnauthorized,
				map[string]string{"message": "unauthorized"})
			return
		}
		tokenString := parts[1]

		// 2 - Проверяем подпись и срок
		claims := &Claims{}
		token, err := jwt.ParseWithClaims(tokenString, claims,
			func(t *jwt.Token) (any, error) {
				return h.JWTSecret, nil
			},
			jwt.WithValidMethods([]string{"HS256"}),
			jwt.WithExpirationRequired(),
		)
		if err != nil || !token.Valid {
			writeJSON(w, http.StatusUnauthorized,
				map[string]string{"message": "unauthorized"})
			return
		}

		// 3 - Кладём пользователя в «рюкзак».
		ctx := context.WithValue(r.Context(), UserKey, &claims.User)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func UserFromContext(ctx context.Context) *user.User {
	u, _ := ctx.Value(UserKey).(*user.User)
	return u
}
