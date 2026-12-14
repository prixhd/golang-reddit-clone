# Reddit Clone

Небольшой Reddit-клон: Go-сервер с готовым веб-интерфейсом Asperitas. Сервер предоставляет JSON API для постов, пользователей, комментариев и голосов. Данные хранятся в памяти и сбрасываются после перезапуска приложения.

При запуске в ленту добавляются два демонстрационных поста.

## Возможности

- Раздача веб-интерфейса и статических файлов из `static/`.
- Регистрация и вход с bcrypt-хешированием паролей.
- JWT-аутентификация для операций, которые изменяют данные.
- Создание текстовых постов и постов со ссылками.
- Просмотр ленты, постов по категории и постов пользователя.
- Добавление и удаление комментариев.
- Голосование за пост, против него и отмена голоса.
- Проверка входных данных и прав пользователя.
- Автоматические тесты и GitHub Actions workflow для проверки, сборки и деплоя.

## Требования

- Go 1.27.1 или новее.
- Для деплоя: Ubuntu-сервер с SSH-доступом и архитектурой Linux amd64.

## Запуск

Запускайте команды из корня репозитория:

```sh
go run ./cmd/redditclone
```

Сервер слушает порт `8080`. Веб-интерфейс доступен по адресу [http://localhost:8080](http://localhost:8080), API — по префиксу `/api`.

По умолчанию для локального запуска используется тестовый JWT-секрет. Перед запуском приложения в рабочем окружении задайте собственный секрет:

```sh
export JWT_SECRET="$(openssl rand -hex 32)"
go run ./cmd/redditclone
```

`JWT_SECRET` должен оставаться одинаковым между перезапусками сервера, иначе выданные ранее токены перестанут проходить проверку. Не храните рабочий секрет в репозитории.

## API

Полный контракт с форматами запросов, ответов и кодами ошибок находится в [`api/openapi.yaml`](api/openapi.yaml).

| Метод | Путь | Назначение | Авторизация |
| --- | --- | --- | --- |
| `POST` | `/api/register` | Создать пользователя и получить JWT | Нет |
| `POST` | `/api/login` | Войти и получить JWT | Нет |
| `GET` | `/api/posts` | Получить все посты | Нет |
| `GET` | `/api/posts/{category}` | Получить посты категории | Нет |
| `GET` | `/api/post/{postId}` | Получить пост и увеличить счётчик просмотров | Нет |
| `GET` | `/api/user/{username}` | Получить посты пользователя | Нет |
| `POST` | `/api/posts` | Создать пост | Bearer JWT |
| `POST` | `/api/post/{postId}` | Добавить комментарий | Bearer JWT |
| `DELETE` | `/api/post/{postId}/{commentId}` | Удалить комментарий | Bearer JWT |
| `GET` | `/api/post/{postId}/upvote` | Проголосовать за пост | Bearer JWT |
| `GET` | `/api/post/{postId}/downvote` | Проголосовать против поста | Bearer JWT |
| `GET` | `/api/post/{postId}/unvote` | Отменить свой голос | Bearer JWT |
| `DELETE` | `/api/post/{postId}` | Удалить свой пост | Bearer JWT |

Для защищённых маршрутов передавайте токен в заголовке `Authorization: Bearer <token>`.
Маршруты голосования используют `GET` для совместимости с готовым интерфейсом, хотя изменяют данные.

Регистрация:

```sh
curl -i http://localhost:8080/api/register \
  -H 'Content-Type: application/json' \
  -d '{"username":"alice","password":"password123"}'
```

Создание текстового поста:

```sh
curl -i http://localhost:8080/api/posts \
  -H 'Authorization: Bearer <token>' \
  -H 'Content-Type: application/json' \
  -d '{"title":"A Go question","category":"programming","type":"text","text":"What are you building?"}'
```

Публичные запросы списка также принимают завершающий слеш: `GET /api/posts/`.

## Проверки

Запустить тесты:

```sh
go test ./...
```

Запустить статический анализ:

```sh
go vet ./...
```

## Структура проекта

```text
api/                  контракт OpenAPI
cmd/redditclone/      запуск HTTP-сервера и API-тесты
internal/auth/        регистрация, вход и проверка JWT
internal/handler/     обработчики HTTP-запросов
internal/post/        модели и потокобезопасное хранилище постов
internal/user/        модели и потокобезопасное хранилище пользователей
static/               веб-интерфейс, CSS и JavaScript
deploy/               systemd service и скрипт активации релиза
.github/workflows/    CI/CD workflow
```

## CI/CD и деплой

Workflow в `.github/workflows/ci-cd.yml` запускается для pull request в `main` и для обновлений этой ветки. Он выполняет `go test -race ./...` и `go vet ./...`, собирает приложение для Linux amd64 вместе со статическими файлами и сохраняет архив сборки.

Деплой выполняется только после успешной сборки при push в `main`. Он включается после подготовки сервера и создания GitHub Actions variable `DEPLOY_ENABLED=true`. В GitHub Environment `production` потребуются secrets `DEPLOY_HOST`, `DEPLOY_USER`, `DEPLOY_SSH_KEY` и `DEPLOY_KNOWN_HOSTS`.

На сервере нужен systemd service из [`deploy/redditclone@.service`](deploy/redditclone@.service), каталог `/opt/redditclone` и файл `/etc/redditclone/redditclone.env` со значением `JWT_SECRET`. Скрипт [`deploy/deploy.sh`](deploy/deploy.sh) активирует новый релиз и проверяет, что веб-интерфейс отвечает. При неудачной проверке обновления он пытается вернуть предыдущую версию.

Для ветки `main` настройте защиту в GitHub: требуйте pull request и успешную проверку `test`, запретите force push и обход правил. Подробные правила описаны в [документации GitHub](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches).
