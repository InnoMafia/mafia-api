# mafia-api

Go API платформы спортивной мафии InnoMafia. Один Go-сервис принимает вызовы
gRPC и HTTP/JSON. Для запуска с вебом и PostgreSQL используйте
[mafia-ops](https://github.com/InnoMafia/mafia-ops).

## Локальная работа

Для сборки нужны Go 1.27.4 и Make, для генерации и проверок — Buf 1.75.0.
Для запуска задайте подключение к PostgreSQL 18 и идентификатор рабочего пространства в `MAFIA_LOCAL_JUDGE_CLUB`.

```bash
make generate
make check
MAFIA_LOCAL_JUDGE_CLUB=local DATABASE_URL='postgresql://localhost/mafia' go run ./cmd/api
```

`HTTP_ADDR` по умолчанию `127.0.0.1:8080`, `GRPC_ADDR` —
`127.0.0.1:9090`. В Docker HTTP и gRPC доступны внутри сети Compose,
а Caddy принимает оба протокола на общем внешнем адресе.

| Маршрут | Ответ при доступной базе | Ответ при недоступной базе |
| --- | --- | --- |
| `GET /healthz` | 204 | 204 |
| `GET /readyz` | 204 | 503 |
| `GET /api/v1/status` | 200, `{"status":"ready"}` | 503 с кодом gRPC `Unavailable` |
| `PlatformService/GetServiceStatus` | `status: "ready"` | gRPC `Unavailable` |

Для интеграционных тестов задайте `MAFIA_TEST_DATABASE_URL` с адресом отдельной
тестовой базы PostgreSQL. Проверки создают и удаляют собственную схему.
Без этой переменной `make check` пропускает тесты с PostgreSQL. CI поднимает
для них отдельный контейнер.

## Контракт

Игры создаются и сохраняются через `GameService`. Судейский пульт передаёт
команды с текущей ревизией, а API проверяет права и обновляет протокол в
PostgreSQL. Клиент ведёт таймер сам. API хранит сведения о записи речи,
которые нужны для выставления кандидатов и начисления фолов, без времени
окончания речи. HTTP-контракт игр доступен через `/api/games-openapi.json`.
Переменная `MAFIA_LOCAL_JUDGE_CLUB` выбирает рабочее пространство. Права
на объекты проверяются сервером при каждом запросе. Вход по электронной
почте и паролю через `POST /api/v1/auth` создаёт сессию на семь дней.
HTTP-клиент передаёт cookie `inno_session`, клиент gRPC — метаданные
`inno-session`. Для HTTPS включите `MAFIA_SECURE_COOKIES=true`.
Для выдачи прав первого администратора при регистрации задайте секрет
`MAFIA_ADMIN_TOKEN` длиной от 24 байт. Локальный `make dev` в mafia-ops
генерирует его автоматически.

Для каждого сервиса в `api/` есть один `.proto` с RPC, типами запросов и ответов
и HTTP-привязками `google.api.http`. [Пример контракта](api/mafia/platform/v1/platform.proto)

У каждого Protobuf-сервиса своя папка в `internal/handler/`, у каждого RPC
свой Go-файл в этой папке. Код, который дописывает разработчик, хранится
в исходниках соответствующего слоя.
[Пример обработчика](internal/handler/platform/get_service_status.go)

`make generate` запускает Buf и обновляет файлы в `gen/`.

- Go-сообщения и gRPC-клиент/сервер в `gen/go`;
- HTTP/JSON-шлюз на gRPC-Gateway в `gen/go`;
- OpenAPI 3.1 в `gen/openapi`.

Сервер отдаёт документ по `GET /api/openapi.json`. Swagger UI читает его по
тому же адресу. После локального запуска через Compose страница доступна по
[http://127.0.0.1:8787/api/docs/](http://127.0.0.1:8787/api/docs/).

Веб-клиент генерирует TypeScript-типы из этого артефакта. CI регенерирует
файлы и сравнивает их с коммитом.

```bash
curl --fail http://127.0.0.1:8080/api/v1/status
curl --fail http://127.0.0.1:8080/api/openapi.json
buf curl --reflect=false --schema . --protocol grpc \
  http://127.0.0.1:9090/mafia.platform.v1.PlatformService/GetServiceStatus
```

Структура каталогов и связи между пакетами описаны в
[архитектуре API](docs/architecture.md).
