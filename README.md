# CashCraft — система аналитики личных трат

Google Таблицы (Apps Script), `curl` и другие клиенты обращаются к Gateway по
HTTP локально или HTTPS на публичном стенде. Gateway по gRPC вызывает два сервиса:

- [`auth`](proto/auth/v1/auth.proto) регистрирует аккаунты, хранит хеши паролей
  в PostgreSQL и выдаёт JWT при входе;
- [`ledger`](ledger/README.md) хранит бюджеты и расходы в PostgreSQL, проверяет
  лимиты, строит отчёты и при включённом Redis кеширует чтение.

[`gateway`](gateway/README.md) проверяет Bearer-токен на финансовых маршрутах,
передаёт его в gRPC metadata, а Ledger повторно проверяет подпись и берёт
владельца из `sub`. Списки, записи, импорты, отчёты и экспорт изолированы по
владельцу. `GET /ping` проверяет HTTP-процесс Gateway; при запуске Gateway
отдельно дожидается готовности Auth и Ledger по gRPC health check.

В Ledger доменные типы и интерфейсы находятся в `internal/domain`, бизнес-правила —
в `internal/service`, адаптер gRPC — в `internal/grpcserver`, PostgreSQL и Redis —
в `internal/repository`. Сборка зависимостей находится в `internal/app`; миграции
Goose запускаются отдельно. Общие protobuf-контракты лежат в [`proto/`](proto/).

## Запуск через Docker Compose

Понадобятся Docker с Compose (`up --wait`), Go 1.25.x, Make, Goose, OpenSSL,
`curl` и `jq`. Команды выполняются из корня репозитория в Bash. Если Goose ещё
не установлен, выполните `go install github.com/pressly/goose/v3/cmd/goose@v3.29.0`.

```bash
test -f .env || cp .env.example .env
```

Auth нужен RSA-приватный ключ в `JWT_PRIVATE_KEY_B64`, а Gateway и Ledger —
соответствующий открытый ключ в `JWT_PUBLIC_KEY_B64`. Оба значения — Base64 от
PEM. Если в `.env` уже есть рабочая пара, используйте её. Если ключей для
локального стенда ещё нет, сгенерируйте их:

```bash
umask 077
KEY_DIR=$(mktemp -d)
openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:3072 -out "$KEY_DIR/private.pem"
openssl pkey -in "$KEY_DIR/private.pem" -pubout -out "$KEY_DIR/public.pem"
export JWT_PRIVATE_KEY_B64=$(openssl base64 -A -in "$KEY_DIR/private.pem")
export JWT_PUBLIC_KEY_B64=$(openssl base64 -A -in "$KEY_DIR/public.pem")
rm "$KEY_DIR/private.pem" "$KEY_DIR/public.pem"
rmdir "$KEY_DIR"
```

Если ключи уже экспортированы в текущем терминале, повторно генерировать их
не нужно. Когда в `.env` ещё нет строк `JWT_PRIVATE_KEY_B64=` и
`JWT_PUBLIC_KEY_B64=`, сохраните эту пару в файле:

```bash
chmod 600 .env && printf '\nJWT_PRIVATE_KEY_B64=%s\nJWT_PUBLIC_KEY_B64=%s\n' \
  "${JWT_PRIVATE_KEY_B64:?Сначала сгенерируйте приватный ключ}" \
  "${JWT_PUBLIC_KEY_B64:?Сначала сгенерируйте публичный ключ}" >> .env
```

Если в `.env` уже есть пустые строки с этими переменными, заполните их вместо
добавления новых. Docker Compose читает `.env` из корня проекта, поэтому в
новом терминале заново экспортировать ключи для Compose не нужно.

Не публикуйте приватный ключ. Используйте одну пару на всех перезапусках стенда:
смена ключа делает ранее выданные токены недействительными. В публичном окружении
настройте постоянное хранение ключей по [инструкции публикации](gateway/README_DEPLOY.md).

Для проверки Redis включите обе настройки команды ниже. Если кеш не нужен,
оставьте `COMPOSE_PROFILES` и `REDIS_ADDR` незаданными.

```bash
export COMPOSE_PROFILES=cache REDIS_ADDR=redis:6379
docker compose config --quiet
docker compose up -d --wait db
make migrate-up
make compose-up
docker compose ps
curl -fsS http://localhost:8080/ping  # pong
```

Goose запускается на хосте: `DATABASE_URL` из `.env` должен указывать на
опубликованный `DB_HOST_PORT` (по умолчанию `5432`). Контейнеры используют
`AUTH_DATABASE_URL` и `LEDGER_DATABASE_URL` с адресом `db:5432`. Для отдельных
ролей миграций можно задать `AUTH_MIGRATION_DATABASE_URL` и
`LEDGER_MIGRATION_DATABASE_URL`. Auth и Ledger ведут отдельные журналы Goose.
На прежней схеме Ledger `001` миграция `002` применима только к пустым таблицам
расходов и бюджетов. Для проверки обновления используйте копию БД; порядок и
ограничения описаны в [README Ledger](ledger/README.md#миграции).

`make compose-down` останавливает стек и сохраняет том PostgreSQL.

### Локальный запуск Go-процессов

Можно оставить в Compose только PostgreSQL: на свежем стенде выполните
`docker compose up -d --wait db` и `make migrate-up`, как указано выше.
В каждом из трёх терминалов экспортируйте переменные нужного процесса
из той же пары ключей и выполните из корня репозитория:

```bash
# Терминал 1: экспортирован JWT_PRIVATE_KEY_B64; Auth слушает :50052.
DATABASE_URL='postgres://postgres:postgres@127.0.0.1:5432/cashapp?sslmode=disable' go -C auth run ./cmd
# Терминал 2: экспортирован JWT_PUBLIC_KEY_B64; Ledger слушает :50051.
DATABASE_URL='postgres://postgres:postgres@127.0.0.1:5432/cashapp?sslmode=disable' go -C ledger run ./cmd
# Терминал 3: экспортирован JWT_PUBLIC_KEY_B64; Gateway слушает :8080.
go -C gateway run .
```

Если у базы другой `DB_HOST_PORT`, подставьте его в оба адреса. Для Redis в
этом режиме задайте Ledger `REDIS_ADDR` с адресом, доступным с хоста.

## Быстрая проверка API

Зарегистрируйте новый локальный аккаунт и получите токен (срок — 900 секунд):

```bash
BASE_URL=http://localhost:8080
credentials=$(jq -nc --arg username "demo-$(date +%s)-$$" \
  '{username:$username,password:"demo-local-only-2026"}')
curl -fsS "$BASE_URL/api/auth/register" -H 'Content-Type: application/json' --data "$credentials"
TOKEN=$(curl -fsS "$BASE_URL/api/auth/login" -H 'Content-Type: application/json' \
  --data "$credentials" | jq -er '.access_token')
api() { curl -fsS -H "Authorization: Bearer $TOKEN" "$@"; }

api "$BASE_URL/api/budgets" -H 'Content-Type: application/json' \
  --data '{"category":"Еда","limit":500}'
api "$BASE_URL/api/transactions" -H 'Content-Type: application/json' \
  --data '{"category":" еда ","amount":250,"description":"обед","date":"2025-09-10"}'

SUMMARY="$BASE_URL/api/reports/summary?from=2025-09-10&to=2025-09-10"
api "$SUMMARY"              # {"еда":250}
api "$SUMMARY&format=full"  # total=250, budget_limit=500, budget_usage_percent=50
```

Бюджет накопительный: Ledger сравнивает лимит с суммой всех расходов владельца
по категории плюс новый расход, независимо от даты. Ровно на лимит записать
можно, сверх лимита одиночная запись получает `409`. Без бюджета расход
разрешён. Регистр и внешние пробелы не меняют ключ: `Еда`, `ЕДА` и `еда`
используют один бюджет и одну строку отчёта; расходы и экспорт сохраняют
исходное написание категории. Обе даты отчёта включены. По умолчанию видны
только категории с расходами в периоде; `format=full` добавляет общий итог,
текущие бюджеты, включая категории без расходов, и проценты использования.

### Пакетный JSON и CSV

```bash
api "$BASE_URL/api/transactions/bulk?workers=2" -H 'Content-Type: application/json' \
  --data '[{"category":"еда","amount":250,"date":"2025-09-11"},{"category":"ЕДА","amount":251,"date":"2025-09-11"}]'
# 200: accepted=1, rejected=1, ошибка с index=1

csv_dir=$(mktemp -d)
printf 'amount,category,description,date\n40,такси,поездка,2025-09-10\n' > "$csv_dir/import.csv"
api "$BASE_URL/api/transactions/import.csv" -H 'Content-Type: text/csv; charset=utf-8' \
  --data-binary @"$csv_dir/import.csv"
api "$BASE_URL/api/transactions/export.csv" -o "$csv_dir/transactions.csv"
```

JSON bulk принимает массив; `workers` — от 1 до 32 (по умолчанию 4), `index` —
индекс с нуля. CSV использует UTF-8 и заголовок `amount,category,description,date`;
импорт принимает до 1 МБ и 1000 записей, а ошибки содержат физический номер
начала записи. Ошибка структуры CSV отклоняет файл целиком. Успешный ответ
импорта может содержать отклонённые строки. При прерывании сначала проверьте
список расходов (`GET /api/transactions`), чтобы не записать строки повторно.
HTTP-экспорт не ограничен 1 МБ; этот предел действует для скачивания в меню
таблицы. Форматы и HTTP-статусы приведены в [README Gateway](gateway/README.md).

## Проверка сценария задания

Из корня репозитория:

```bash
make build
make test
coverage_dir=$(mktemp -d)
for module in gateway ledger auth; do
  go -C "$module" test -race -coverprofile="$coverage_dir/$module.cover.out" ./... || break
  go -C "$module" tool cover -func="$coverage_dir/$module.cover.out"
done
```

Если Go в `PATH` другой версии, используйте Go 1.25.x для Ledger, например
`make build test LEDGER_GO=/path/to/go1.25/bin/go`, и ту же версию для его
`go test -race`. Профили покрытия хранятся вне репозитория.

Для локальной приёмки проверьте два аккаунта до и после прогрева кеша, расходы
ниже, ровно на границе и сверх лимита, конкурирующие записи, полный отчёт за день
и диапазон, Redis [hit/miss и TTL](ledger/README.md#проверка-redis), смешанный CSV
и CSV с ошибкой структуры. После перезапуска базы, Auth, Ledger и Gateway
повторите вход, сверьте списки и отчёт. На публичном стенде проверьте `/ping`
по HTTPS и `401` без токена, затем отправку расхода, отчёт, импорт и скачивание
из [меню приватной таблицы](google-sheets/README.md). Для сдачи сохраните
результаты тестов, профили, вывод Redis и материалы таблицы без учётных данных
и токенов. Пошаговый сценарий в рабочей копии спецификации —
`specs/001-complete-expense-analytics/quickstart.md`.

### Проверка таймаута и остановки heartbeat

На локальном учебном стенде с `REQUEST_TIMEOUT=2s` откройте `docker compose exec db
psql -U postgres -d cashapp` в отдельном терминале и выполните:

```sql
BEGIN;
LOCK TABLE expenses IN ACCESS EXCLUSIVE MODE;
```

С действующим `TOKEN` запросите отчёт за незакешированный диапазон, например:

```bash
curl -i -H "Authorization: Bearer $TOKEN" \
  "$BASE_URL/api/reports/summary?from=2025-09-01&to=2025-09-29"
docker compose logs --tail=50 ledger
```

Ожидается `504` с `{"error":"request timed out or canceled"}`. Блокировка
останавливает чтение до начала расчёта; heartbeat запускается только на этапе
вычислений. В `psql` выполните `ROLLBACK;` и повторите запрос: ожидается `200`.
Запуск и остановку heartbeat при отмене расчёта проверяет тест
`TestReportHeartbeatLifecycle` (`go -C ledger test -race ./internal/service`).

### Генерация gRPC-кода

После изменения `.proto` установите `protoc`, `protoc-gen-go` и
`protoc-gen-go-grpc`, выполните `make proto` из корня и обновляйте сервисы вместе
после применения миграций.
