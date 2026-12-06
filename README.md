# Итоговый проект «Система аналитики личных трат»

Репозиторий содержит два Go-модуля:

- `gateway` — HTTP-шлюз и gRPC-клиент;
- `ledger` — отдельный gRPC-сервис учёта расходов с доступом к PostgreSQL.

Gateway направляет запросы к `/api/*` в Ledger по gRPC. Ledger хранит данные
в PostgreSQL и может использовать Redis как кеш. `GET /ping` проверяет сам Gateway.

## Структура и слои

```text
ledger/
├── api.go                     # публичные типы, ошибки и интерфейс Service
├── app.go                     # публичная фабрика ledger.New(ctx)
├── cmd/                       # запуск gRPC-сервера Ledger
├── ledger/v1/                  # сгенерированный gRPC-пакет Ledger
├── internal/
│   ├── domain/                # сущности, Validate и контракты репозиториев
│   ├── service/               # бизнес-правила бюджетов, транзакций и отчётов
│   ├── grpcserver/             # protobuf ↔ домен, отображение ошибок
│   ├── repository/
│   │   ├── pg/                # PostgreSQL и SQL-запросы
│   │   ├── cached/            # Redis-декораторы репозиториев
│   │   └── memory/            # изолированное хранилище для тестов
│   └── app/                   # окружение, подключения и сборка зависимостей
└── migrations/                # миграции Goose, запускаемые отдельно
gateway/
├── main.go                    # подключение к Ledger и запуск HTTP-сервера
├── internal/api/              # обработчики, DTO, ответы и middleware
└── ledger/v1/                 # локальный сгенерированный gRPC-пакет Gateway
proto/ledger/v1/ledger.proto    # общий контракт gRPC
```

Направление зависимостей:

- домен не зависит от SQL, Redis или HTTP;
- сервис использует только доменные сущности и интерфейсы репозиториев;
- PostgreSQL-репозитории реализуют эти интерфейсы, Redis-декораторы добавляют кеш;
- слой `internal/app` знает о реализациях и собирает сервис;
- каждый Go-модуль импортирует свой сгенерированный пакет; Gateway связывается
  с Ledger только по gRPC.

При добавлении транзакции сервис сначала вызывает `Validate()`, затем получает
бюджет и сумму расходов по категории. Равенство лимиту разрешено, превышение
возвращает `ErrBudgetExceeded` без сохранения записи. Если бюджет не задан,
расход разрешён. Репозитории не выполняют эти бизнес-проверки.

Ledger даёт подключению к PostgreSQL до 10 секунд. Gateway даёт до 10 секунд
проверке готовности Ledger через gRPC health check, затем запускает HTTP-сервер.
Каждый обработчик передаёт `r.Context()` в gRPC, включая дедлайн из middleware.
Пакетный импорт отправляется одним `ImportTransactions`; воркеры работают в Ledger.

## Требования

- Go 1.25 или новее
- PostgreSQL 14 или новее
- Redis 7 или новее (необязательный кеш)
- Docker и Compose с поддержкой `up --wait` для запуска в контейнерах
- Make и Goose для миграций с хоста

## Запуск через Docker Compose

Все команды выполняются из корня репозитория. Если Goose ещё не установлен:

```bash
go install github.com/pressly/goose/v3/cmd/goose@latest
```

```bash
cp .env.example .env             # при необходимости измените значения
docker compose up -d --wait db   # для первого запуска Compose; готовую БД можно использовать сразу
make migrate-up                  # миграции проходят до старта Ledger и Gateway
make compose-up                  # db + ledger + gateway
curl -fsS http://localhost:8080/ping
curl -fsS http://localhost:8080/api/transactions
```

Для поэтапной проверки после миграций выполните `docker compose up -d --build ledger`,
затем `docker compose up -d --build --wait gateway`. В `docker compose logs ledger gateway`
ищите `Ledger gRPC server listening on :50051` и `Gateway connected to Ledger at ledger:50051`.
`make logs` показывает поток логов Gateway и PostgreSQL. `make compose-down` останавливает
стенд и сохраняет том PostgreSQL. `make migrate-up` применяет миграции Ledger, затем Auth;
`make migrate-down` откатывает по одной миграции в обратном порядке: Auth, затем Ledger.
У каждого набора отдельный журнал Goose: `goose_db_version` для Ledger и
`goose_db_version_auth` для Auth.
Для публикации на Linux VM используйте [чек-лист](gateway/README_DEPLOY.md).

### Переменные окружения

| Переменная                                 | Назначение и значение по умолчанию                                                                                                                 |
| ------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------- |
| `DATABASE_URL`                             | DSN для Goose на хосте и для Ledger при запуске напрямую. Пример: `postgres://postgres:postgres@127.0.0.1:5432/cashapp?sslmode=disable`.           |
| `LEDGER_DATABASE_URL`                      | DSN внутри Compose; контейнер Ledger получает его как `DATABASE_URL`. По умолчанию `postgres://postgres:postgres@db:5432/cashapp?sslmode=disable`. |
| `DB_HOST_PORT`                             | Порт PostgreSQL на `127.0.0.1` хоста, `5432`. При изменении обновите порт и в `DATABASE_URL`. Внутри сети порт остаётся `5432`.                    |
| `LEDGER_PORT`                              | Порт gRPC-сервера Ledger, `50051`; Compose не публикует его наружу.                                                                                |
| `LEDGER_ADDR`                              | Адрес gRPC для Gateway: `ledger:<LEDGER_PORT>` в Compose, `localhost:50051` при запуске напрямую.                                                  |
| `GATEWAY_PORT`                             | Порт HTTP-сервера, `8080`.                                                                                                                         |
| `GATEWAY_HOST_PORT`                        | Порт HTTP на хосте при запуске через Compose, `8080`.                                                                                              |
| `REQUEST_TIMEOUT`                          | Дедлайн HTTP-запроса в формате Go duration, `2s`.                                                                                                  |
| `REDIS_ADDR`, `REDIS_DB`, `REDIS_PASSWORD` | Необязательные настройки кеша Ledger. Индекс БД — `0`, пароль по умолчанию пуст.                                                                   |

Compose читает `.env`; непустые экспортированные значения имеют приоритет.
Для обоих наборов миграций можно использовать один `DATABASE_URL` или задать отдельные
`LEDGER_MIGRATION_DATABASE_URL` и `AUTH_MIGRATION_DATABASE_URL`. Для каждого набора
`make migrate-up` и `make migrate-down` сначала ищут его отдельный DSN в окружении,
затем общий DSN в окружении и только потом те же переменные в `.env` в синтаксисе
shell-присваиваний. У PostgreSQL в Compose — пользователь `postgres`, пароль `postgres`
и БД `cashapp`. Эти настройки применяются при инициализации пустого тома.
Чтобы включить Redis в Compose, задайте в `.env` `COMPOSE_PROFILES=cache` и
`REDIS_ADDR=redis:6379`; без него Ledger читает из PostgreSQL.

### Генерация gRPC-кода

Установите `protoc` и Go-плагины, затем запустите генерацию из корня репозитория:

```bash
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
make proto
```

`make proto` обновляет локальные пакеты Ledger (`gateway/ledger/v1`, `ledger/ledger/v1`)
и Auth (`gateway/auth/v1`, `auth/auth/v1`). Сгенерированные файлы хранятся в Git;
для обычной сборки `protoc` не требуется.

### Быстрая проверка API

```bash
CATEGORY="compose-check-$(date +%s)-$$"
BASE_URL=http://localhost:8080

# 201: создать бюджет; 200: прочитать список бюджетов.
curl -fsi "$BASE_URL/api/budgets" -H 'Content-Type: application/json' \
  -d "{\"category\":\"$CATEGORY\",\"limit\":1000}"
curl -fsi "$BASE_URL/api/budgets"

# 201: создать транзакцию; 200: импортировать одну из двух и прочитать список.
curl -fsi "$BASE_URL/api/transactions" -H 'Content-Type: application/json' \
  -d "{\"amount\":450,\"category\":\"$CATEGORY\",\"date\":\"2025-09-10\"}"
curl -fsi "$BASE_URL/api/transactions/bulk?workers=2" -H 'Content-Type: application/json' \
  -d "[{\"amount\":50,\"category\":\"$CATEGORY\",\"date\":\"2025-09-11\"},{\"amount\":-1,\"category\":\"$CATEGORY\"}]"
curl -fsi "$BASE_URL/api/transactions"

# 200: сумма для новой категории — 500.
curl -fsi "$BASE_URL/api/reports/summary?from=2025-09-10&to=2025-09-11"
```

Новые записи видны в отчёте сразу, даже если он уже был в кеше. У bulk ожидаются
`accepted: 1`, `rejected: 1` и ошибка с индексом `1`.

Чтобы проверить зависимость API от gRPC на локальном стенде, выполните
`docker compose stop ledger`. `/ping` продолжит возвращать `200`.
Повторите `GET /api/transactions`: пока gRPC обнаруживает потерю соединения,
запрос может дойти до дедлайна (`504`); после обнаружения недоступности Ledger
Gateway вернёт `500`. Выполните `docker compose start ledger` и снова запросите
список: после восстановления gRPC-соединения Gateway вернёт `200` без перезапуска.

## PostgreSQL и Redis для локального запуска без Compose

Быстрый запуск PostgreSQL и Redis через Docker:

```bash
docker run --name cashcraft-postgres \
  -e POSTGRES_USER=postgres \
  -e POSTGRES_PASSWORD=postgres \
  -e POSTGRES_DB=cashapp \
  -p 5432:5432 -d postgres:18-alpine

docker run --name cashcraft-redis \
  -p 6379:6379 -d redis:7-alpine
```

Настройка подключения по умолчанию подходит для этих контейнеров:

```bash
export DATABASE_URL='postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable'
export REDIS_ADDR=localhost:6379
export REDIS_DB=0
export REDIS_PASSWORD=''
```

Если `DATABASE_URL` не задана, Ledger собирает DSN из `DB_HOST`, `DB_PORT`,
`DB_USER`, `DB_PASS` и `DB_NAME`.

Установите Goose и примените миграции до запуска сервисов:

```bash
go install github.com/pressly/goose/v3/cmd/goose@latest
goose -dir ./ledger/migrations postgres "$DATABASE_URL" up
```

Откат последней миграции:

```bash
goose -dir ./ledger/migrations postgres "$DATABASE_URL" down
```

## Локальный запуск сервисов без Compose

После запуска PostgreSQL и применения миграций запустите сервисы в двух терминалах
из корня репозитория (`DATABASE_URL` на хосте должен быть экспортирован для Ledger):

```bash
# Терминал 1
go -C ledger run ./cmd
```

```bash
# Терминал 2
LEDGER_ADDR=localhost:50051 go -C gateway run .
```

Gateway будет доступен на порту `8080`. `make build` собирает те же приложения
в `bin/ledger` и `bin/gateway`. При SIGINT/SIGTERM сервисы дают активным запросам
до 5 секунд на завершение.

## Проверка проектов

`make test` запускает `go test ./...` в каждом из двух независимых Go-модулей.
Проверки можно запустить отдельно:

```bash
cd gateway
go test ./...
go test -race ./...
go vet ./...
go build ./...

cd ../ledger
go test ./...
go test -race ./...
go vet ./...
go build ./...
```

### Тесты и покрытие

Запустить тесты с построением отчёта о покрытии можно из корня репозитория:

```bash
cd ledger
go test ./... -cover -coverprofile=cover.out
go tool cover -html=cover.out -o cover.html

cd ../gateway
go test ./... -cover -coverprofile=cover.out
go tool cover -html=cover.out -o cover.html
```

HTML-отчёт будет сохранён в `cover.html` соответствующего модуля.
Для автоматических тестов PostgreSQL, Redis, Docker и миграции не нужны:

- домен проверяется отдельно;
- тесты сервиса получают новые in-memory репозитории или тестовые реализации
  интерфейсов для проверки ошибок и передачи контекста;
- SQL-запросы проверяются через `sqlmock`, Redis-кеш — через `miniredis`;
- параллельный запуск расчётов, отмена воркеров и завершение heartbeat
  проверяются отдельными тестами; `-race` проверяет доступ к результатам;
- тесты фабрики проверяют сборку, отмену контекста и закрытие ресурсов;
- API-тесты внедряют подменный gRPC-клиент, проверяя DTO, контекст и HTTP-статусы.

Эти тесты не заменяют интеграционную проверку реального PostgreSQL. Ручной
сценарий с реальными зависимостями приведён ниже.

## Таймауты запросов

Ко всем API-ручкам Gateway применяется middleware с `context.WithTimeout`.
По умолчанию на обработку запроса выделяется **2 секунды**. Настройка читается
один раз при запуске из `REQUEST_TIMEOUT` в формате Go duration:

```bash
cd gateway
REQUEST_TIMEOUT=2s go run .
# Для проверки отмены: остановите предыдущий процесс и запустите:
REQUEST_TIMEOUT=50ms go run .
```

Если переменная отсутствует или пуста, используется `2s`. Некорректное,
нулевое или отрицательное значение не позволяет серверу запуститься.

При превышении таймаута или ошибке отмены контекста API возвращает
**504 Gateway Timeout**, `Content-Type: application/json; charset=utf-8` и:

```json
{ "error": "request timed out or canceled" }
```

Контекст передаётся через `r.WithContext(ctx)` в обработчики и далее в Ledger,
PostgreSQL (`QueryContext`, `QueryRowContext`, `ExecContext`) и Redis. При отмене
расчёт прекращается, метод дожидается воркеров и завершения heartbeat.
Ответ буферизуется до завершения HTTP-обработчика: после истечения дедлайна клиент
не получит частичный JSON или случайный `200`.

Отмена кооперативная: middleware не убивает Go-горутину принудительно,
обработчики и зависимости должны учитывать контекст. Здесь нет отдельной
горутины HTTP-обработчика, оставляемой работать после ответа `504`. Если клиент
уже закрыл соединение, доставить ему ответ невозможно, но контекст всё равно
отменяется и освобождает ресурсы.

## API Gateway

Ответы `/api/*` возвращаются с заголовком `Content-Type: application/json; charset=utf-8`. Ошибки возвращаются в формате `{"error":"описание ошибки"}`. `GET /ping` возвращает `pong` как обычный текст.

### Эндпоинты

| Метод | Путь                                                 | Описание                       | Успех                                                 |
| ----- | ---------------------------------------------------- | ------------------------------ | ----------------------------------------------------- |
| GET   | `/ping`                                              | Проверка доступности Gateway   | 200 OK                                                |
| POST  | `/api/transactions`                                  | Создать транзакцию             | 201 Created                                           |
| POST  | `/api/transactions/bulk`                             | Импортировать пакет транзакций | 200 OK (в том числе при отклонении отдельных записей) |
| GET   | `/api/transactions`                                  | Список транзакций              | 200 OK                                                |
| POST  | `/api/budgets`                                       | Создать или обновить бюджет    | 201 Created                                           |
| GET   | `/api/budgets`                                       | Список бюджетов                | 200 OK                                                |
| GET   | `/api/reports/summary?from=YYYY-MM-DD&to=YYYY-MM-DD` | Сводный отчёт                  | 200 OK                                                |

### Коды ошибок

| HTTP | gRPC                               | Ситуация                                                                                  |
| ---- | ---------------------------------- | ----------------------------------------------------------------------------------------- |
| 400  | `InvalidArgument`                  | Ошибка валидации. Некорректное тело запроса или параметры Gateway также возвращают `400`. |
| 409  | `FailedPrecondition`, `Aborted`    | Превышение бюджета.                                                                       |
| 504  | `DeadlineExceeded`                 | Дедлайн RPC. Middleware также возвращает `504` при дедлайне или отмене HTTP-запроса.      |
| 500  | `Internal`, `Unavailable` и прочие | Внутренняя ошибка или недоступный Ledger.                                                 |

### Примеры cURL

Примеры ответов ниже предполагают новую БД; ID выдаёт PostgreSQL, поэтому
в существующей БД он может отличаться. Для повторяемой проверки без конфликтов
с прежними данными используйте сценарий в конце README.

**Создание транзакции:**

```bash
curl -X POST http://localhost:8080/api/transactions \
  -H "Content-Type: application/json" \
  -d '{"amount":450,"category":"еда","description":"ланч","date":"2025-09-10"}'
```

Ответ (201 Created):

```json
{
  "id": 1,
  "amount": 450,
  "category": "еда",
  "description": "ланч",
  "date": "2025-09-10"
}
```

**Пакетный импорт транзакций:**

`POST /api/transactions/bulk` принимает JSON-массив объектов в том же формате,
что и одиночный POST: `amount`, `category`, `description`, `date`. Необязательный
query-параметр `workers` задаёт размер пула (целое число от 1 до 32, по умолчанию 4).
Некорректный JSON, тело не в виде массива объектов или некорректный `workers`
дают `400` без запуска импорта.

```bash
curl -i -X POST 'http://localhost:8080/api/transactions/bulk?workers=4' \
  -H 'Content-Type: application/json' \
  -d '[
    {"amount":120,"category":"книги","description":"учебник","date":"2025-09-10"},
    {"amount":-20,"category":"книги","description":"ошибка суммы","date":"2025-09-10"}
  ]'
```

Ожидаемый ответ на новой БД (`200 OK`):

```json
{
  "accepted": 1,
  "rejected": 1,
  "errors": [{ "index": 1, "error": "transaction amount must be positive" }]
}
```

`accepted` — число сохранённых транзакций, `rejected` — число отклонённых (например,
из-за валидации или превышения бюджета). Индексы в `errors` начинаются с нуля и
отсортированы по возрастанию. Воркеры не гарантируют порядок сохранения: если на
всю категорию бюджета не хватает, заранее неизвестно, какая из записей пройдёт первой.

Пустой пакет с настройками по умолчанию возвращает `200 OK` и
`{"accepted":0,"rejected":0,"errors":[]}`:

```bash
curl -i -X POST 'http://localhost:8080/api/transactions/bulk' \
  -H 'Content-Type: application/json' -d '[]'
```

При таймауте или отмене HTTP-запроса Gateway возвращает `504` с JSON
`{"error":"request timed out or canceled"}`. Частичная сводка не передаётся через
неуспешный RPC; уже сохранённые транзакции не откатываются. Не повторяйте
весь пакет после `504` без проверки записей: повторный запрос может создать дубли.

**Ошибка валидации (400):**

```bash
curl -X POST http://localhost:8080/api/transactions \
  -H "Content-Type: application/json" \
  -d '{"amount":-100,"category":"","description":"","date":""}'
```

Ответ:

```json
{ "error": "transaction amount must be positive" }
```

**Список транзакций:**

```bash
curl http://localhost:8080/api/transactions
```

Ответ (200 OK):

```json
[
  {
    "id": 1,
    "amount": 450,
    "category": "еда",
    "description": "ланч",
    "date": "2025-09-10"
  }
]
```

**Создание бюджета:**

```bash
curl -X POST http://localhost:8080/api/budgets \
  -H "Content-Type: application/json" \
  -d '{"category":"еда","limit":1000}'
```

Ответ (201 Created):

```json
{ "category": "еда", "limit": 1000 }
```

**Ошибка валидации бюджета (400):**

```bash
curl -X POST http://localhost:8080/api/budgets \
  -H "Content-Type: application/json" \
  -d '{"category":"","limit":0}'
```

Ответ:

```json
{ "error": "budget limit must be positive" }
```

**Список бюджетов:**

```bash
curl http://localhost:8080/api/budgets
```

Ответ (200 OK):

```json
[{ "category": "еда", "limit": 1000 }]
```

**Превышение бюджета (409):**

```bash
curl -X POST http://localhost:8080/api/budgets \
  -H "Content-Type: application/json" \
  -d '{"category":"еда","limit":500}'

curl -X POST http://localhost:8080/api/transactions \
  -H "Content-Type: application/json" \
  -d '{"amount":600,"category":"еда","description":"обед","date":"2025-09-10"}'
```

Ответ:

```json
{ "error": "budget exceeded" }
```

**Сводный отчёт:**

```bash
curl 'http://localhost:8080/api/reports/summary?from=2025-09-01&to=2025-09-30'
curl 'http://localhost:8080/api/reports/summary?from=2025-09-01&to=2025-09-30'
```

`from` и `to` обязательны, имеют формат `YYYY-MM-DD`, `from <= to`.
Обе границы периода включены; одинаковые даты задают отчёт за один день.
Ответ — JSON-объект, где ключом служит категория, а значением — сумма расходов:

```json
{ "еда": 1234.56, "транспорт": 789 }
```

Числа приведены для примера и зависят от сохранённых расходов. Если расходов
за период нет, ответ — `{}`. Отсутствие даты, неверный формат, несуществующая
дата или обратный диапазон возвращают `400` с `{"error":"описание ошибки"}`.
Отмена расчёта возвращает `504`, описанный в разделе «Таймауты запросов».

При отсутствии кеша Ledger получает `DISTINCT` категорий расходов за период.
Для каждой категории отдельная горутина считает сумму в PostgreSQL с тем же
контекстом. `sync.WaitGroup` ожидает завершения; каждый воркер записывает
только свой элемент среза, результаты читаются после `Wait()`. Ошибка воркера
отменяет остальные вычисления, частичный отчёт не возвращается.

Во время расчёта работает одна heartbeat-горутина с `time.Ticker` на 400 мс.
Она пишет `report calculation in progress`; при завершении или отмене тикер
останавливается и горутина завершается до возврата из метода. На попадании
в кеш воркеры и heartbeat не запускаются.

Готовый результат кешируется в Redis на 30 секунд. После успешной записи расхода
все диапазоны отчётов инвалидируются, в том числе при импорте. Список бюджетов
кешируется на 20 секунд и инвалидируется после успешного изменения бюджета.
Если Redis недоступен, Ledger возвращает данные из PostgreSQL. Ledger формирует
карту сумм для gRPC-ответа, а Gateway сериализует её в HTTP JSON.

## Проверка сценария задания

После применения миграций и запуска PostgreSQL, Ledger и Gateway выполните
в отдельном терминале. Используется новая категория для каждого запуска;
сценарий добавляет тестовые данные и не очищает существующие таблицы.

```bash
CATEGORY="проверка-слоев-$(date +%s)-$$"

# 201: установить бюджет и 200: прочитать список (заполняет кеш).
curl -i -X POST http://localhost:8080/api/budgets \
  -H 'Content-Type: application/json' \
  -d "{\"category\":\"$CATEGORY\",\"limit\":1000}"
curl -i http://localhost:8080/api/budgets

# 201: обновить тот же бюджет; следующий GET должен показать лимит 500,
# а не закешированный 1000. Запись категории должна остаться одна.
curl -i -X POST http://localhost:8080/api/budgets \
  -H 'Content-Type: application/json' \
  -d "{\"category\":\"$CATEGORY\",\"limit\":500}"
curl -i http://localhost:8080/api/budgets

# 201: расход в пределах бюджета; ответ содержит ID.
curl -i -X POST http://localhost:8080/api/transactions \
  -H 'Content-Type: application/json' \
  -d "{\"amount\":450,\"category\":\"$CATEGORY\",\"description\":\"ланч\",\"date\":\"2025-09-10\"}"

# 409: {"error":"budget exceeded"}; эта транзакция не должна сохраниться.
curl -i -X POST http://localhost:8080/api/transactions \
  -H 'Content-Type: application/json' \
  -d "{\"amount\":100,\"category\":\"$CATEGORY\",\"date\":\"2025-09-11\"}"

# 201: точное достижение лимита разрешено.
curl -i -X POST http://localhost:8080/api/transactions \
  -H 'Content-Type: application/json' \
  -d "{\"amount\":50,\"category\":\"$CATEGORY\",\"date\":\"2025-09-11\"}"

# 201: отдельная категория без бюджета также разрешена.
curl -i -X POST http://localhost:8080/api/transactions \
  -H 'Content-Type: application/json' \
  -d "{\"amount\":150,\"category\":\"$CATEGORY-без-бюджета\",\"date\":\"2025-09-12\"}"

# 400: {"error":"transaction amount must be positive"}.
curl -i -X POST http://localhost:8080/api/transactions \
  -H 'Content-Type: application/json' -d '{"amount":-100}'

# 400: {"error":"invalid request body"}.
curl -i -X POST http://localhost:8080/api/budgets \
  -H 'Content-Type: application/json' -d '{"category":'

# 200: у $CATEGORY две транзакции с суммой 500; отклонённого расхода нет.
curl -i http://localhost:8080/api/transactions

# 200: сумма для $CATEGORY — 500, для категории без бюджета — 150.
curl -i 'http://localhost:8080/api/reports/summary?from=2025-09-01&to=2025-09-30'
curl -i 'http://localhost:8080/api/reports/summary?from=2025-09-01&to=2025-09-30'
```

Новые суммы видны сразу после записи расхода. Затем выполните `docker compose restart gateway`
из корня репозитория. При локальном запуске вместо этого остановите Gateway через
Ctrl+C и снова выполните `go run .` из каталога `gateway`. Повторите GET-запросы:
бюджет, ID и транзакции должны сохраниться. Новая категория не требует сброса
данных или `TRUNCATE`.

Дополнительно проверьте ошибки отчёта: отсутствие `from` или `to` возвращает
`400` с `{"error":"from and to query parameters are required"}`, неверная дата
или обратный диапазон — `400` с
`{"error":"from and to must be valid dates with from <= to"}`.

### Проверка таймаута и остановки heartbeat

1. Выполните запрос отчёта из примера выше: ожидаются `200` и суммы по категориям.
   Для проверки дедлайна и периодического heartbeat используйте таймаут `2s`:

   ```bash
   REQUEST_TIMEOUT=2s docker compose up -d --wait gateway
   ```

2. Для воспроизводимого таймаута нужна задержка: быстрый запрос, особенно из
   Redis, может успеть даже за 1 мс. На **локальной учебной БД**, в отдельном
   терминале откройте psql и временно заблокируйте чтение таблицы:

   ```bash
   docker exec -it cashcraft-postgres psql -U postgres -d cashapp
   ```

   Если Ledger подключён к базе из Compose, откройте `psql` в ней:

   ```bash
   docker compose exec db psql -U postgres -d cashapp
   ```

   ```sql
   BEGIN;
   LOCK TABLE expenses IN ACCESS EXCLUSIVE MODE;
   ```

   После сообщения `LOCK TABLE` оставьте эту сессию открытой. Блокировка не
   меняет данные, но временно задерживает и другие обращения к таблице.

3. Выберите незакешированный диапазон. Например, дождитесь истечения TTL
   отчёта (30 секунд без запросов к нему) и выполните:

   ```bash
   curl -i 'http://localhost:8080/api/reports/summary?from=2025-09-01&to=2025-09-29'
   ```

   Ожидается `504` с `{"error":"request timed out or canceled"}`. В журнале
   `docker compose logs ledger` ищите сообщения:

   ```text
   report calculation in progress
   report heartbeat stopped; calculation interrupted (ctx.Done): context canceled
   ```

   Ledger может указать `context deadline exceeded` вместо `context canceled`,
   если дедлайн RPC сработает раньше, чем придёт отмена от Gateway.

4. В терминале psql проверьте отсутствие оставшихся ожидающих SQL-запросов:

   ```sql
   SELECT pid, state, wait_event_type, query
   FROM pg_stat_activity
   WHERE datname = current_database()
     AND pid <> pg_backend_pid()
     AND wait_event_type = 'Lock';
   ```

   Если нет других клиентов, результат должен быть пустым. Затем **обязательно**
   освободите блокировку и закройте psql:

   ```sql
   ROLLBACK;
   \q
   ```

5. Верните обычный таймаут командой `docker compose up -d --wait gateway`
   (значение будет взято из `.env`) и повторите запрос без блокировки — ожидается `200`.

Завершение всех воркеров до возврата и остановка heartbeat дополнительно
проверяются автоматическими тестами, включая `go test -race ./...`.
