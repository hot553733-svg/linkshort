# LinkShort — сервис сокращения ссылок на Go

REST API: создаёт короткие ссылки, делает редирект и считает переходы.
Каждый переход отправляется в RabbitMQ, пул горутин-воркеров обновляет счётчик
в PostgreSQL и дописывает строку в текстовый журнал `visits.log`.

## Запуск

```bash
go mod tidy          # один раз: создаст go.sum (закоммитьте его)
docker compose up --build
```

- Swagger UI: http://localhost:8080/swagger/
- RabbitMQ UI: http://localhost:15672 (guest / guest)

## Пример

```bash
curl -X POST localhost:8080/api/links -H 'Content-Type: application/json' \
     -d '{"url":"https://go.dev/doc/","code":"godoc"}'
curl -i localhost:8080/godoc          # 302 -> https://go.dev/doc/
curl localhost:8080/api/links/godoc   # clicks увеличится через мгновение
```

Начальный импорт из текстового файла: `go run ./cmd/server -seed seed.txt`.

## Соответствие заданию

| Тема | Где в проекте |
|---|---|
| Модули и пакеты | `go.mod`, пакеты в `internal/*`, `cmd/server` |
| Текстовые файлы | `internal/fileio` — журнал `visits.log`, чтение `seed.txt` |
| JSON | REST API, экспорт/импорт `/api/links/export`, `/api/links/import` |
| Конкурентность | `internal/worker` — пул горутин; мьютексы в `fileio` и `broker`; graceful shutdown |
| База данных | `internal/storage` — PostgreSQL (`database/sql`) |
| Сетевое программирование | `internal/api` — HTTP-сервер (`net/http`) |
| Swagger UI | `internal/docs` — `/swagger/` |
| Брокер сообщений | `internal/broker` — RabbitMQ |
| Docker | `Dockerfile`, `docker-compose.yml` |
| CI/CD | `.github/workflows/ci.yml` — тесты, сборка и публикация образа |

## Тесты

```bash
go test ./... -race
```
