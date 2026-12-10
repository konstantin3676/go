# Публичное развёртывание CashCraft на Linux VM

[К основному README CashCraft](../README.md)

Нужны Linux VM с Docker и Compose **2.24.4+**, Go и Goose (`goose -version`),
OpenSSL и управляемое DNS-имя, например `api.example.com`. Все команды на VM
выполняются в Bash из корня репозитория. Инструкция рассчитана на новый том
PostgreSQL; для существующей БД сначала сделайте резервную копию и согласуйте
владельцев объектов с ролью миграций.

## 1. DNS и сетевой экран

- Направьте DNS-запись `A` на публичный IPv4 VM; добавляйте `AAAA`, только если
  VM доступна по этому IPv6. Дождитесь обновления DNS.
- Разрешите входящие `80/tcp` и `443/tcp` для Caddy и `22/tcp` с адресов
  администраторов. Остальные входящие порты оставьте закрытыми. Caddy сам
  получает и обновляет доверенный сертификат и перенаправляет HTTP на HTTPS.
- Публичный override снимает публикацию Gateway и PostgreSQL, в том числе на
  loopback VM. Auth, Ledger и Redis доступны только в сетях Compose. Gateway
  не входит в сеть PostgreSQL и не получает его учётные данные.

## 2. Ключи и переменные окружения

```bash
umask 077
cp .env.example .env.public
chmod 600 .env.public
key_dir=$(mktemp -d)

openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 -out "$key_dir/jwt.key"
openssl pkey -in "$key_dir/jwt.key" -pubout -out "$key_dir/jwt.pub"

openssl req -new -x509 -newkey rsa:3072 -nodes -days 3650 \
  -subj '/CN=CashCraft gRPC CA' -addext 'basicConstraints=critical,CA:TRUE' \
  -addext 'keyUsage=critical,keyCertSign,cRLSign' \
  -keyout "$key_dir/ca.key" -out "$key_dir/ca.crt"
sudo install -d -m 0755 /etc/cashcraft/grpc
sudo install -m 0644 "$key_dir/ca.crt" /etc/cashcraft/grpc/
for service in auth ledger; do
  openssl req -new -newkey rsa:2048 -nodes -subj "/CN=$service" \
    -keyout "$key_dir/$service.key" -out "$key_dir/$service.csr"
  openssl x509 -req -in "$key_dir/$service.csr" -days 365 -sha256 \
    -CA "$key_dir/ca.crt" -CAkey "$key_dir/ca.key" \
    -CAserial "$key_dir/ca.srl" -CAcreateserial \
    -extfile <(printf 'subjectAltName=DNS:%s\nextendedKeyUsage=serverAuth\n' "$service") \
    -out "$key_dir/$service.crt"
  sudo install -m 0644 "$key_dir/$service.crt" /etc/cashcraft/grpc/
done
# Auth работает от UID/GID 65532; Ledger — от root в контейнере.
sudo install -o 65532 -g 65532 -m 0400 "$key_dir/auth.key" /etc/cashcraft/grpc/
sudo install -m 0400 "$key_dir/ledger.key" /etc/cashcraft/grpc/
{
  printf '\nJWT_PRIVATE_KEY_B64=%s\n' "$(openssl base64 -A -in "$key_dir/jwt.key")"
  printf 'JWT_PUBLIC_KEY_B64=%s\n' "$(openssl base64 -A -in "$key_dir/jwt.pub")"
} >> .env.public
```

Сохраните CA-ключ в защищённом хранилище для перевыпуска сертификатов. Контейнеры
его не получают. Сохраняйте пару JWT при перезапусках и обновлениях: приватный
ключ передаётся только Auth через переменную окружения,
Gateway и Ledger получают публичный. После замены файлов gRPC пересоздайте
контейнеры Auth, Ledger и Gateway, чтобы они загрузили новые сертификаты.

В `.env.public` задайте следующие значения. Вместо каждого `<…>` используйте
собственное значение. Для паролей удобно брать отдельные значения из
`openssl rand -hex 32`, тогда их не нужно кодировать для URL.

```dotenv
PUBLIC_DOMAIN=api.example.com
GRPC_TLS_DIR=/etc/cashcraft/grpc
POSTGRES_PASSWORD=<пароль администратора PostgreSQL>
AUTH_DATABASE_URL='postgres://cashcraft_auth:<пароль Auth>@db:5432/cashapp?sslmode=disable'
LEDGER_DATABASE_URL='postgres://cashcraft_ledger:<пароль Ledger>@db:5432/cashapp?sslmode=disable'
```

Оставьте порты сервисов из `.env.example`. При необходимости включите Redis,
раскомментировав `COMPOSE_PROFILES=cache` и `REDIS_ADDR=redis:6379`. Локальный
`DATABASE_URL` из примера в публичном стеке не используется.

## 3. PostgreSQL, миграции и запуск

Установите статический Linux-бинарник Goose на VM (например,
`CGO_ENABLED=0 go install github.com/pressly/goose/v3/cmd/goose@v3.29.0`).
Затем запустите только PostgreSQL и создайте отдельные роли:

```bash
public() {
  docker compose --env-file .env.public -f docker-compose.yml -f compose.public.yml "$@"
}
docker compose config --quiet
public config --quiet
public up -d --wait db
public exec db psql -v ON_ERROR_STOP=1 -U postgres -d cashapp
```

В `psql` введите команды ниже. `\password` запрашивает пароль интерактивно;
для Auth и Ledger используйте те же значения, что в `.env.public`.

```sql
CREATE ROLE cashcraft_migrate LOGIN;
CREATE ROLE cashcraft_auth LOGIN;
CREATE ROLE cashcraft_ledger LOGIN;
\password cashcraft_migrate
\password cashcraft_auth
\password cashcraft_ledger
ALTER DATABASE cashapp OWNER TO cashcraft_migrate;
REVOKE ALL ON DATABASE cashapp FROM PUBLIC;
GRANT CONNECT ON DATABASE cashapp TO cashcraft_auth, cashcraft_ledger;
REVOKE ALL ON SCHEMA public FROM PUBLIC;
GRANT USAGE ON SCHEMA public TO cashcraft_ledger;
\q
```

Goose запускается в одноразовом контейнере с сетевым пространством PostgreSQL.
Порт БД остаётся непубличным, учётные данные миграций не получают приложения.
При запросе введите пароль роли `cashcraft_migrate` (в примере — случайная
шестнадцатеричная строка):

```bash
read -rsp 'Пароль cashcraft_migrate: ' migration_password; printf '\n'
export GOOSE_DRIVER=postgres
export GOOSE_DBSTRING="postgres://cashcraft_migrate:${migration_password}@127.0.0.1:5432/cashapp?sslmode=disable"
unset migration_password
goose_bin="$(go env GOPATH)/bin/goose"
db_container=$(public ps -q db)
run_goose() {
  docker run --rm --network "container:$db_container" \
    --env GOOSE_DRIVER --env GOOSE_DBSTRING \
    --mount "type=bind,src=$goose_bin,dst=/goose,readonly" \
    --mount "type=bind,src=$PWD/$1/migrations,dst=/migrations,readonly" \
    --entrypoint /goose postgres:18-alpine -dir /migrations -table "$2" up
}
run_goose ledger goose_db_version && run_goose auth goose_db_version_auth
unset GOOSE_DBSTRING GOOSE_DRIVER
```

Продолжайте после успешных миграций обоих сервисов. Выдайте права только на
таблицы, нужные каждому приложению, и запустите стек:

```bash
public exec -T db psql -v ON_ERROR_STOP=1 -U postgres -d cashapp <<'SQL'
GRANT USAGE ON SCHEMA auth TO cashcraft_auth;
GRANT SELECT, INSERT ON auth.accounts TO cashcraft_auth;
GRANT SELECT, INSERT, UPDATE ON public.ledger_accounts, public.budgets TO cashcraft_ledger;
GRANT SELECT, INSERT ON public.expenses TO cashcraft_ledger;
SQL
public up -d --build --wait
public ps
```

При обновлении сначала снова применяйте миграции, затем обновляйте приложения.
Для остановки используйте `public down`: тома PostgreSQL и Caddy сохранятся.

## 4. Проверка с внешней машины

Проверьте из другой сети с системным хранилищем доверенных сертификатов. Для
команд ниже нужны `curl`, `openssl` и `jq`:

```bash
base=https://api.example.com
curl -fsS --max-time 10 "$base/ping"                 # pong
curl -sS -o /dev/null -w '%{http_code}\n' \
  "$base/api/transactions"                        # 401

username="deploy-check-$(openssl rand -hex 4)"
password=$(openssl rand -hex 16)
auth_request() {
  printf '{"username":"%s","password":"%s"}' "$username" "$password" |
    curl -fsS --max-time 10 -H 'Content-Type: application/json' \
      --data-binary @- "$base/api/auth/$1"
}
auth_request register | jq -e 'has("id")'
auth_request login | jq -e '.token_type == "Bearer" and (.access_token | length > 0)'
unset password
```

В `public ps` публикации должны быть только у Caddy (`80`, `443`); с внешней
машины проверьте, что `8080`, `5432`, `50051`, `50052` и `6379` недоступны.
Для диагностики используйте `public logs --tail=50 caddy gateway auth ledger`.
