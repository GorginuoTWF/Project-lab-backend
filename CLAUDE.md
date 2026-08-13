# Project-lab-backend

## Стек

Go 1.25, `net/http` (без фреймворка), `lib/pq` (Postgres-драйвер), `golang.org/x/crypto/bcrypt`.
Вся логика — в одном `main.go` (~840 строк): подключение к БД, HTTP-хендлеры, встроенная
HTML-страница логина/регистрации в константе `htmlUI`.

## База данных

Postgres. Таблица `users(id, name, email, password)`. Подключение через env-переменные
`DB_HOST` / `DB_PORT` / `DB_USER` / `DB_PASSWORD` / `DB_NAME` / `DB_SSLMODE` (дефолты — под
локальный `localhost:5432`, см. `RUN.md`).

## API

- `POST /api/register`, `POST /api/login` — bcrypt-хеширование паролей.
- `GET /api/users`, `GET/PUT/DELETE /api/users/{id}` — CRUD пользователей.
- `GET /` — встроенная HTML-страница логина/регистрации (рабочий самостоятельный UI).

## Важно: это НЕ `s6v41k/4VISO`

`s6v41k/4VISO` — совершенно другой, чужой репозиторий (Express + Mongoose + MongoDB на бэке,
Vue 3 + Vite + TS на фронте). Он лежит **отдельно**, вне рабочего воркспейса, по абсолютному
пути:

```
C:\Users\knile\OneDrive\Web Fundamentals\_reference\4VISO-main
```

Этот путь — **read-only донор спецификации**. Из него не копируется код, не запускаются
команды, не делается `git init`/`npm install`. Единственное, что из него извлекается — описание
доменной модели своими словами, зафиксированное в `docs/PORTING_SPEC.md`.

## Чем этот репозиторий владеет

- Go-бэкендом на `net/http` + Postgres.
- Встроенной HTML-страницей (`htmlUI`).
- `docs/PORTING_SPEC.md` — спецификацией переноса недостающих сущностей из донора.

## Чем НЕ владеет

- Angular-фронтендом — это отдельный репозиторий, `Project-lab-frontend` (соседняя папка,
  свой `CLAUDE.md`).
- Ничем из `s6v41k/4VISO` (Express/Mongoose/Vue/MongoDB) — ни кодом, ни данными, ни доменной
  логикой напрямую. Только описанием поведения, извлечённым в `PORTING_SPEC.md`.
- Никакой связкой с фронтендом: сейчас `Project-lab-frontend` работает автономно, весь его
  стейт — в `localStorage`, HTTP-запросов к этому бэкенду он не делает (осознанное решение,
  см. `Project-lab-frontend/CLAUDE.md`).
