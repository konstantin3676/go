# CashCraft — система аналитики личных трат

CashCraft помогает записывать расходы, задавать накопительные бюджеты по
категориям и строить отчёты за выбранный период. Расходы можно загружать
пакетом и переносить между приложениями через CSV.

**Шаблон UI:** [настроенная Google Таблица CashCraft](https://docs.google.com/spreadsheets/d/14Wi1muhH9Ymw6rSXbdntXPp-iNmPGPz3Cq3WpEs7xzs/edit?usp=sharing).

**Адрес развёрнутого бэкенда:** `https://136.234.171.86`.

- [Локальный запуск](#локальный-запуск) и [проверка через Swagger](#быстрая-проверка-в-swagger)
- [Подключение Google Таблиц](google-sheets/README.md)
- [Публичное развёртывание с HTTPS](deploy/README.md)

## Локальный запуск

Понадобятся Docker с Compose (`up --wait`), Go 1.25.x, Make, Goose, OpenSSL и
`curl`. Для проверок из терминала понадобится также `jq`. Команды выполняются
из корня репозитория в Bash. Если Goose ещё не установлен, выполните
`go install github.com/pressly/goose/v3/cmd/goose@v3.29.0`.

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
настройте постоянное хранение ключей по [инструкции развёртывания](deploy/README.md).

```bash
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
Для обновления существующей базы см. [ограничения миграции `002`](#миграции).

Откройте [Swagger UI](http://localhost:8080/docs/). Если меняли
`GATEWAY_HOST_PORT`, подставьте свой порт в адреса `/ping` и `/docs/`.
Локальный Compose включает Swagger по умолчанию; `SWAGGER_UI_ENABLED=0`
в `.env` отключает его после пересоздания Gateway.

`make compose-down` останавливает стек и сохраняет том PostgreSQL.

### Redis (необязательно)

Чтобы включить кеш, раскомментируйте `COMPOSE_PROFILES=cache` и
`REDIS_ADDR=redis:6379` в `.env`, затем выполните `make compose-up`.
При пустом `REDIS_ADDR` Ledger работает без Redis.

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
SWAGGER_UI_ENABLED=1 go -C gateway run .
```

Если у базы другой `DB_HOST_PORT`, подставьте его в оба адреса. Для Redis в
этом режиме задайте Ledger `REDIS_ADDR` с адресом, доступным с хоста.
Gateway по умолчанию подключается к `localhost:50052` (Auth) и
`localhost:50051` (Ledger). Если изменили адреса, задайте `AUTH_ADDR` и
`LEDGER_ADDR` в окружении Gateway.

## Как проверить работу CashCraft

### Быстрая проверка в Swagger

Откройте [Swagger UI](http://localhost:8080/docs/). Для каждого запроса
раскройте маршрут, нажмите **Try it out**, заполните поля и нажмите **Execute**.

| Шаг                                 | Запрос                                                                                                                       | Что должно получиться                                                                               |
| ----------------------------------- | ---------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------- |
| 1. Создайте новый локальный аккаунт | `POST /api/auth/register` с `{"username":"demo-local","password":"demo-local-only-2026"}`. Если имя занято, выберите другое. | `201`, ID и имя аккаунта.                                                                           |
| 2. Войдите                          | `POST /api/auth/login` с теми же данными. Вставьте `access_token` в **Authorize** без префикса `Bearer`.                     | `200`, токен действителен 900 секунд.                                                               |
| 3. Установите бюджет                | `POST /api/budgets` с `{"category":"Еда","limit":500}`                                                                       | `201`, бюджет категории `еда` с лимитом `500`.                                                      |
| 4. Запишите расход                  | `POST /api/transactions` с `{"category":" еда ","amount":250,"description":"обед","date":"2025-09-10"}`                      | `201`, расход с ID.                                                                                 |
| 5. Получите отчёт                   | `GET /api/reports/summary`: `from` и `to` — `2025-09-10`, `format` — `full`.                                                 | `200`, `total: 250`, `budget_limit: 500`, `budget_usage_percent: 50`. Без `format` — `{"еда":250}`. |
| 6. Превысьте лимит                  | Повторите шаг 4 с `amount: 251` и `category: "ЕДА"`.                                                                         | `409`, итог отчёта остаётся `250`.                                                                  |

### Импорт и экспорт CSV

В том же аккаунте откройте `POST /api/transactions/import.csv` в Swagger и
вставьте CSV целиком в поле тела запроса (`text/csv`):

```csv
amount,category,description,date
40,такси,поездка,2025-09-10
-5,еда,неверная сумма,2025-09-10
```

Ожидается `200`: `accepted: 1`, `rejected: 1`, ошибка на строке `3`. В полном
отчёте за `2025-09-10` итог станет `290`. Вызовите
`GET /api/transactions/export.csv` и нажмите **Download file**. В файле должны
быть заголовок и два расхода: на `250` и `40`. Без закрывающей кавычки в
кавычечном поле CSV API вернёт `400`, даже если до ошибки есть корректные строки;
выгрузка после такого запроса останется прежней.

Для отдельного показа в Google Таблицах есть [готовый CSV](examples/csv/expenses-demo.csv)
и [сценарий демонстрации](google-sheets/README.md#демо-с-готовым-csv): 22 принятые
записи, 2 отклонённые, итог отчёта — 2060.

### Автоматические тесты

**Через Docker, без установки Go.** С запущенным Docker выполните из корня
репозитория:

```bash
docker run --rm \
  --mount "type=bind,src=$PWD,dst=/src,readonly" \
  --workdir /src \
  --env GOTOOLCHAIN=local \
  golang:1.25-bookworm \
  make test
```

Образ содержит Go 1.25 и `make`. Команда запускает тесты всех трёх модулей;
поднимать Compose, PostgreSQL и Redis не нужно.

**С локальным Go — сборка и тесты:**

```bash
make build
make test
```

Цели `make build` и `make test` требуют Go 1.25.x для Ledger. Если в `PATH`
стоит другая версия, укажите путь к Go 1.25.x через `LEDGER_GO`:
`make build test LEDGER_GO=/path/to/go1.25/bin/go`.

### Покрытие тестов

Из корня репозитория запустите тесты с `-race` и выведите покрытие по функциям.
Этот блок вызывает `go test` напрямую, поэтому проверка на Go 1.25.x из
`Makefile` не применяется.

```bash
(
  set -e
  coverage_dir=$(mktemp -d)
  printf 'Профили покрытия: %s\n' "$coverage_dir"
  for module in gateway ledger auth; do
    go -C "$module" test -race -coverprofile="$coverage_dir/$module.cover.out" ./...
    go -C "$module" tool cover -func="$coverage_dir/$module.cover.out"
  done
)
```

Профили покрытия сохраняются во временном каталоге; его путь выводится в терминал.

### Изоляция аккаунтов и перезапуск

1. Создайте второй аккаунт и вставьте его токен в **Authorize** (при необходимости
   сначала нажмите **Logout**). `GET /api/budgets` и `GET /api/transactions`
   должны вернуть `[]`, полный отчёт за ту же дату — `total: 0`.
2. Выполните `make compose-down`, затем `make compose-up`. Это перезапустит
   контейнеры, сохранив том PostgreSQL. Миграции повторно запускать не нужно.
3. Войдите в первый аккаунт. Проверьте, что бюджет, расходы и итог отчёта
   совпадают с результатом до перезапуска. Если выполнили пример CSV, итог — `290`.

Для проверки на границе лимита установите в новой категории бюджет `0.30`
и запишите расходы `0.10` и `0.20`: оба должны сохраниться, следующий на `0.01`
получит `409`. Для проверки конкурентной записи установите другой бюджет на
`100` и отправьте из двух вкладок два расхода по `60` в эту категорию: ожидаются
один `201` и один `409`.

### Токен для проверок из терминала

Используйте имя и пароль аккаунта, созданного в Swagger. Если срок токена истёк,
повторите этот блок. Для нестандартного порта измените `BASE_URL`.

```bash
BASE_URL=http://localhost:8080
read -rp 'Имя аккаунта: ' username
read -rsp 'Пароль: ' password; printf '\n'
TOKEN=$(
  jq -nc --arg username "$username" --arg password "$password" \
    '{username: $username, password: $password}' |
    curl -fsS "$BASE_URL/api/auth/login" -H 'Content-Type: application/json' \
      --data-binary @- | jq -er '.access_token'
)
unset password
api() { curl -sS -H "Authorization: Bearer ${TOKEN:?Сначала войдите в аккаунт}" "$@"; }
```

### Проверка Redis

Включите [Redis](#redis-необязательно) и [получите токен аккаунта](#токен-для-проверок-из-терминала). Возьмите
диапазон, который этот аккаунт ещё не запрашивал, чтобы первый отчёт
действительно рассчитывался из PostgreSQL:

```bash
summary="$BASE_URL/api/reports/summary?from=2025-09-09&to=2025-09-10&format=full"
api --fail "$BASE_URL/api/budgets"; printf '\n'
api --fail "$summary"; printf '\n'
api --fail "$summary"; printf '\n'
docker compose logs --tail=50 ledger | grep -E 'report cache (hit|miss)'
for pattern in 'ledger:v1:budgets:*' 'ledger:v2:summary:*'; do
  printf '%s\n' "$pattern"
  docker compose exec -T redis redis-cli --scan --pattern "$pattern" |
    while IFS= read -r key; do
      docker compose exec -T redis redis-cli TTL "$key" </dev/null
    done
done
```

Первый отчёт даёт `miss`, второй — `hit` с тем же результатом. Сразу после
чтения TTL активных ключей положительный и не превышает 20 секунд для бюджетов
и 30 секунд для отчёта. Через 30 секунд без обновления ключа запрос снова даёт
`miss`. Измените бюджет для `еда`, например с `500` на `1000`, и сразу запросите
тот же отчёт: он должен показывать новый лимит и использование `25%` при
расходе `250`, даже до истечения TTL прежнего ключа.

### Проверка таймаута и остановки heartbeat

На локальном стенде с `REQUEST_TIMEOUT=2s` (значение по умолчанию) откройте `docker compose exec db
psql -U postgres -d cashapp` в отдельном терминале и выполните:

```sql
BEGIN;
LOCK TABLE expenses IN ACCESS EXCLUSIVE MODE;
```

С [действующим токеном](#токен-для-проверок-из-терминала) запросите отчёт за
незакешированный диапазон, например:

```bash
api -i "$BASE_URL/api/reports/summary?from=2025-09-01&to=2025-09-29"
docker compose logs --tail=50 ledger
```

Ожидается `504` с `{"error":"request timed out or canceled"}`. Блокировка
останавливает чтение до начала расчёта; heartbeat запускается только на этапе
вычислений. В `psql` выполните `ROLLBACK;` и повторите запрос: ожидается `200`.
Запуск и остановку heartbeat при отмене расчёта проверяет тест
`TestReportHeartbeatLifecycle` (`go -C ledger test -race ./internal/service`).

Проверки публичного HTTPS и работы в браузере Google Таблиц описаны в
[инструкции развёртывания](deploy/README.md#5-проверка-с-внешней-машины) и
[инструкции Таблиц](google-sheets/README.md#проверка-на-публичном-стенде).

## Как устроен CashCraft

Google Таблицы и другие HTTP-клиенты обращаются к Gateway, который вызывает
Auth и Ledger по gRPC. Auth хранит хеши паролей в PostgreSQL и выдаёт JWT.
Gateway проверяет Bearer-токен и передаёт его в gRPC metadata. Ledger проверяет
его повторно, определяет владельца по `sub` и ограничивает чтение и запись
данными этого аккаунта. `GET /ping` проверяет HTTP-сервер Gateway; при запуске
Gateway отдельно дожидается готовности Auth и Ledger по gRPC health check.

- **Бюджет.** Ledger сравнивает лимит с расходами за всё время плюс новый расход.
  Расход ровно на остаток и расход без бюджета разрешены. Для бюджета и отчёта
  категория сопоставляется без учёта регистра и внешних пробелов; список и
  экспорт сохраняют исходное написание. PostgreSQL сериализует записи одного
  владельца: проверка лимита и запись выполняются в одной транзакции.
- **Отчёт.** Обе даты включены. Ответ по умолчанию — суммы по категориям с
  расходами. `format=full` добавляет общий итог, текущие бюджеты (в том числе
  без расходов) и проценты использования. Ledger считает категории параллельно;
  при отмене запроса вычисления и heartbeat завершаются.
- **Кеш.** Redis хранит бюджеты и отчёты с ключами, включающими владельца и
  ревизию данных. Новая запись меняет ревизию в PostgreSQL, поэтому старый
  результат больше не используется. Если Redis недоступен, Ledger читает из
  PostgreSQL.
- **Импорт и экспорт.** Структурная ошибка отклоняет весь запрос; ошибки
  отдельных расходов возвращаются вместе со счётчиками принятых и отклонённых
  записей. Пакетный JSON использует от 1 до 32 воркеров (по умолчанию 4) и
  возвращает индексы ошибок с нуля. CSV обрабатывается в порядке файла;
  в ошибках указаны физические номера начала записей. Импорт CSV принимает
  UTF-8 до 1 МБ и 1000 записей; ограничение 1 МБ
  на скачивание относится к меню Таблиц. HTTP-экспорт отдаёт полный файл.
  После прерванного импорта проверьте список расходов перед повтором: часть
  записей могла сохраниться.

Маршруты, схемы и HTTP-статусы описаны в
[OpenAPI](gateway/internal/api/docs/openapi.yaml) и доступны в Swagger UI.

## Разработка и миграции

- [`gateway/`](gateway/) — HTTP API, проверка токенов и gRPC-клиенты.
- [`auth/`](auth/) — регистрация, вход и выдача JWT.
- [`ledger/`](ledger/) — бизнес-правила в `internal/service`, доменные типы в
  `internal/domain`, gRPC-адаптер в `internal/grpcserver`, работа с хранилищами
  в `internal/repository`, сборка зависимостей в `internal/app`.
- [`proto/`](proto/) — общие protobuf-контракты. После изменения `.proto`
  установите `protoc`, `protoc-gen-go` и `protoc-gen-go-grpc` и выполните `make proto`.

Для Ledger используйте Go 1.25.x. Ключи категорий вычисляются через
`strings.TrimSpace` и Unicode case folding (`cases.Fold()`). Перед обновлением
версий Go или `golang.org/x/text` (сейчас `v0.36.0`) сравните ключи на существующих категориях:
если результат меняется, проверьте, не совпадут ли ключи двух бюджетов одного
владельца, прежде чем пересчитывать ключи в базе.

### Миграции

Goose запускается отдельно от сервисов. Ledger ведёт журнал `goose_db_version`,
Auth — `goose_db_version_auth`. Перед обновлением со схемы Ledger `001`
остановите все экземпляры Ledger и другие процессы, которые записывают в
`budgets` или `expenses`. Оставьте PostgreSQL запущенным, сделайте резервную
копию и проверьте миграцию `002_owner_scope` на отдельной копии БД.

`002` применяется только при пустых `budgets` и `expenses`. Если есть записи,
Goose откатывает попытку и данные сохраняются; такую БД нужно переносить
отдельно с явным назначением владельцев. Автоматического отката `002` нет:
для возврата восстановите резервную копию. После миграций обновляйте сервисы вместе.
