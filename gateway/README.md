# Gateway

Gateway предоставляет HTTP API для бюджетов, расходов и сводного отчёта.
Данные сохраняются Ledger в PostgreSQL, а отчёты кешируются Ledger в Redis.

## Инициализация и зависимости

Gateway подключается к отдельному процессу Ledger по `LEDGER_ADDR` и ждёт до
10 секунд ответа `SERVING` от gRPC health check. При ошибке запуска Gateway
завершается. `GET /ping` проверяет только HTTP-процесс Gateway.

Обработчики `/api/*` передают `r.Context()` в gRPC-клиент из `ledger/v1`.
Пакетный импорт использует один вызов `ImportTransactions`. Контракт находится в
[`proto/ledger/v1/ledger.proto`](../proto/ledger/v1/ledger.proto).
Валидацию сущностей и бюджетное правило выполняет Ledger. Gateway отвечает
за JSON, параметры запроса и преобразование ошибок: `InvalidArgument` → `400`,
`FailedPrecondition` или `Aborted` → `409`, `DeadlineExceeded` → `504`,
остальные статусы RPC → `500`. Отмена HTTP-контекста также даёт `504`.
Формат ошибки: `{"error":"описание ошибки"}`.

## Запуск

Для [запуска через Compose](../README.md#запуск-через-docker-compose) поднимите
PostgreSQL, примените `make migrate-up` и выполните `make compose-up`.
Для [запуска без Compose](../README.md#локальный-запуск-сервисов-без-compose)
сначала запустите Ledger, затем выполните из корня репозитория:

```bash
LEDGER_ADDR=localhost:50051 go -C gateway run .
curl -fsS http://localhost:8080/ping # в другом терминале: pong
```

`LEDGER_ADDR` по умолчанию — `localhost:50051` (`ledger:50051` в Compose
с настройками по умолчанию), `GATEWAY_PORT` — `8080`, `REQUEST_TIMEOUT` — `2s`.
При SIGINT/SIGTERM Gateway ждёт до 5 секунд завершения текущих HTTP-запросов,
затем закрывает gRPC-соединение. Для запуска на VM см. [README_DEPLOY.md](README_DEPLOY.md).

## Проверка API

Пример рассчитан на категорию без прежних расходов. В корневом README есть
[быстрая проверка API с пакетным импортом](../README.md#быстрая-проверка-api)
и [сценарий с проверкой перезапуска](../README.md#проверка-сценария-задания).

```bash
curl -X POST http://localhost:8080/api/budgets \
  -H 'Content-Type: application/json' \
  -d '{"category":"еда","limit":1000}'

curl -X POST http://localhost:8080/api/transactions \
  -H 'Content-Type: application/json' \
  -d '{"amount":450,"category":"еда","description":"ланч","date":"2025-09-10"}'

curl -i -X POST http://localhost:8080/api/transactions \
  -H 'Content-Type: application/json' \
  -d '{"amount":600,"category":"еда","description":"ужин","date":"2025-09-11"}'

curl http://localhost:8080/api/transactions
curl http://localhost:8080/api/budgets

curl 'http://localhost:8080/api/reports/summary?from=2025-09-01&to=2025-09-30'
curl 'http://localhost:8080/api/reports/summary?from=2025-09-01&to=2025-09-30'
```

Превышающая лимит транзакция возвращает `409 Conflict`. Если включён Redis, списки бюджетов
кешируются в Redis на 20 секунд и кеш сбрасывается при изменении бюджета.
Повторный запрос отчёта в течение 30 секунд получает результат из Redis.

### Сводный отчёт

`GET /api/reports/summary?from=2025-09-01&to=2025-09-30`
возвращает объект сумм по категориям, например:

```json
{"еда":1234.56,"транспорт":789}
```

Без расходов ответ — `{}`. Обе даты обязательны, формат — `YYYY-MM-DD`,
`from <= to`, границы включены. Ошибки параметров возвращают `400` и JSON-ошибку.

## Таймауты запросов

Middleware применяется ко всем API-ручкам, создаёт `context.WithTimeout` и
передаёт его через `r.WithContext(ctx)`. По умолчанию таймаут — **2 секунды**.
Изменение требует перезапуска Gateway:

```bash
REQUEST_TIMEOUT=50ms go run .
# Вернуть обычное значение после проверки:
REQUEST_TIMEOUT=2s go run .
```

Пустая или отсутствующая переменная означает `2s`; неверное, нулевое или
отрицательное значение — ошибка запуска. При отмене или истечении времени
возвращается `504 Gateway Timeout` с JSON:

```json
{"error":"request timed out or canceled"}
```

Отмена передаётся Ledger через gRPC: SQL и вычисления используют контекст RPC,
Ledger дожидается завершения работников и heartbeat при расчёте отчёта.
Ответы HTTP буферизуются, чтобы не отправлять
частичный JSON после дедлайна. Закрывшему соединение клиенту доставить `504`
невозможно, но его контекст всё равно отменяет работу.

Воспроизводимая проверка с задержкой PostgreSQL без искусственного `Sleep`
в коде приведена в [корневом README](../README.md#проверка-таймаута-и-остановки-heartbeat).

## Автоматические проверки

Из каталога `gateway`:

```bash
go test ./...
go test -race ./...
go vet ./...
go build ./...
```

API-тесты внедряют подменный gRPC-клиент. Проверяются DTO, передача контекста,
коды ответов, валидация дат, формат отчёта, таймаут и ошибки отмены контекста.
