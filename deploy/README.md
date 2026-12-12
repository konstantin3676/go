# Публичное развёртывание CashCraft

[К основному README CashCraft](../README.md)

Инструкция рассчитана на чистую **Ubuntu 24.04 LTS**, учётную запись с `sudo`,
постоянный публичный IPv4 и новый том PostgreSQL. Для переноса существующей БД
сначала сделайте резервную копию и проверьте владельцев объектов и права ролей.

## 1. Подготовка VM

Установите системные утилиты и добавьте [официальный репозиторий Docker](https://docs.docker.com/engine/install/ubuntu/):

```bash
sudo apt update
sudo apt install -y ca-certificates curl git openssl
sudo install -m 0755 -d /etc/apt/keyrings
sudo curl -fsSL https://download.docker.com/linux/ubuntu/gpg -o /etc/apt/keyrings/docker.asc
sudo chmod a+r /etc/apt/keyrings/docker.asc

cat <<EOF | sudo tee /etc/apt/sources.list.d/docker.sources >/dev/null
Types: deb
URIs: https://download.docker.com/linux/ubuntu
Suites: $(. /etc/os-release && printf '%s' "$VERSION_CODENAME")
Components: stable
Architectures: $(dpkg --print-architecture)
Signed-By: /etc/apt/keyrings/docker.asc
EOF

sudo apt update
sudo apt install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
sudo systemctl enable --now docker
sudo usermod -aG docker "$USER"
```

Группа `docker` даёт права уровня `root`; добавляйте в неё только администраторов.
Переподключитесь по SSH, чтобы обновились группы, и проверьте установку:

```bash
docker run --rm hello-world
docker compose version
```

Нужен Compose **2.24.4 или новее**: файл `compose.public.yml` использует `!reset`
для удаления локальных публикаций портов. Затем получите репозиторий:

```bash
git clone https://github.com/konstantin3676/go.git cashcraft
cd cashcraft
```

Дальше выполняйте команды на VM в Bash из корня репозитория, если не указано иное.
Go и Goose на VM устанавливать не нужно: сборка сервисов и миграции идут в Docker.

## 2. Публичный IPv4 и сетевой экран

1. Возьмите постоянный публичный IPv4 из панели провайдера. В примерах ниже
   `136.234.171.86` — адрес стенда CashCraft, который подставляется в Google Таблицах.
   При развёртывании на другой VM замените его своим IPv4. DNS-запись не нужна.
2. В сетевом экране провайдера разрешите входящие `80/tcp` и `443/tcp` из интернета,
   а `22/tcp` — с адресов администраторов. Порт `80` нужен для проверки адреса
   при выпуске сертификата и перенаправления HTTP на HTTPS, `443` — для HTTPS.
3. Снаружи путь запроса такой: **интернет → Caddy → Gateway**. Только Caddy
   публикует порты приложения на VM. Порты `8080`, `5432`, `50051`, `50052` и `6379`
   открывать не нужно: Gateway, PostgreSQL, Auth, Ledger и Redis работают во
   внутренних сетях Docker. Gateway и PostgreSQL не публикуются даже на
   `127.0.0.1` VM. Gateway обращается к Auth и Ledger по gRPC и не подключается
   к PostgreSQL.

Caddy получает и обновляет [сертификат Let’s Encrypt для IP](https://letsencrypt.org/2026/01/15/6day-and-ip-general-availability/)
с профилем `shortlived`. Сертификат действует около шести дней. Том Caddy
`caddy_data` хранит сертификаты и данные ACME между перезапусками.

## 3. Настройки и ключи

### 3.1. Создать `.env.public` и подготовить пароли

Команда создаёт файл с правами `600` и не перезаписывает существующий файл:

```bash
(umask 077; set -o noclobber; cat .env.example > .env.public)
```

Для администратора PostgreSQL, Auth, Ledger и роли миграций нужны четыре разных
пароля. Сгенерируйте каждое значение отдельно командой `openssl rand -hex 32`.
Шестнадцатеричные пароли можно вставлять в URL без дополнительного кодирования.
Отредактируйте `.env.public`: замените существующие URL и добавьте настройки
публичного стека. Пароль роли миграций сохраните отдельно — он понадобится в §4.

```dotenv
PUBLIC_DOMAIN=136.234.171.86
GRPC_TLS_DIR=/etc/cashcraft/grpc
POSTGRES_PASSWORD=<пароль администратора PostgreSQL>
AUTH_DATABASE_URL='postgres://cashcraft_auth:<пароль Auth>@db:5432/cashapp?sslmode=disable'
LEDGER_DATABASE_URL='postgres://cashcraft_ledger:<пароль Ledger>@db:5432/cashapp?sslmode=disable'
```

`PUBLIC_DOMAIN` — имя настройки Caddy; здесь укажите IPv4 без `https://` и порта.
`db` в URL — имя сервиса PostgreSQL в сети Compose. Оставьте порты из примера.
Для Redis раскомментируйте `COMPOSE_PROFILES=cache` и `REDIS_ADDR=redis:6379`.
Локальный `DATABASE_URL` в публичном стеке не используется.

### 3.2. Выпустить ключи подписи JWT

Auth подписывает токены приватным ключом, а Gateway и Ledger проверяют подпись
публичным. Команды создают RSA-пару и записывают её в `.env.public` в формате
Base64, который ожидает Compose. Выполните этот шаг один раз; при обновлениях
сохраняйте ту же пару, иначе выданные токены перестанут работать.

```bash
key_dir=$(mktemp -d)
openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 -out "$key_dir/jwt.key"
openssl pkey -in "$key_dir/jwt.key" -pubout -out "$key_dir/jwt.pub"
{
  printf '\nJWT_PRIVATE_KEY_B64=%s\n' "$(openssl base64 -A -in "$key_dir/jwt.key")"
  printf 'JWT_PUBLIC_KEY_B64=%s\n' "$(openssl base64 -A -in "$key_dir/jwt.pub")"
} >> .env.public
```

### 3.3. Выпустить внутренние сертификаты gRPC

В той же сессии Bash создайте внутренний центр сертификации (CA) в каталоге
`$key_dir`. Он подписывает сертификаты `auth` и `ledger`, чтобы Gateway мог
проверять, с каким сервисом установил TLS-соединение. Caddy использует отдельный
публичный сертификат и к этому CA не обращается.

```bash
openssl req -new -x509 -newkey rsa:3072 -nodes -days 3650 \
  -subj '/CN=CashCraft gRPC CA' -addext 'basicConstraints=critical,CA:TRUE' \
  -addext 'keyUsage=critical,keyCertSign,cRLSign' \
  -keyout "$key_dir/ca.key" -out "$key_dir/ca.crt"
```

Выпустите сертификат и приватный ключ для каждого сервиса. Имя `auth` или `ledger`
в SAN сертификата совпадает с именем сервиса в Compose.

```bash
for service in auth ledger; do
  openssl req -new -newkey rsa:2048 -nodes -subj "/CN=$service" \
    -keyout "$key_dir/$service.key" -out "$key_dir/$service.csr"
  openssl x509 -req -in "$key_dir/$service.csr" -days 365 -sha256 \
    -CA "$key_dir/ca.crt" -CAkey "$key_dir/ca.key" \
    -CAserial "$key_dir/ca.srl" -CAcreateserial \
    -extfile <(printf 'subjectAltName=DNS:%s\nextendedKeyUsage=serverAuth\n' "$service") \
    -out "$key_dir/$service.crt"
done
```

Установите только те файлы, которые нужны контейнерам. Приватный ключ Auth
должен читаться пользователем `65532` внутри контейнера; Ledger работает от `root`.

```bash
sudo install -d -m 0755 /etc/cashcraft/grpc
sudo install -m 0644 "$key_dir/"{ca,auth,ledger}.crt /etc/cashcraft/grpc/
sudo install -o 65532 -g 65532 -m 0400 "$key_dir/auth.key" /etc/cashcraft/grpc/
sudo install -m 0400 "$key_dir/ledger.key" /etc/cashcraft/grpc/
```

Сохраните `ca.key` и `ca.crt` из `$key_dir` в защищённом хранилище для перевыпуска
внутренних сертификатов, затем удалите временные копии из `$key_dir`. Приватный
ключ CA в контейнеры не передаётся. Сертификаты `auth` и `ledger` действуют год:
после замены файлов пересоздайте контейнеры Auth, Ledger и Gateway.

## 4. База данных, миграции и запуск

### 4.1. Запустить PostgreSQL

Функция `public` каждый раз передаёт Compose один и тот же файл настроек и оба
файла конфигурации. Если открыли новую SSH-сессию, объявите её заново.

```bash
public() {
  docker compose --env-file .env.public -f docker-compose.yml -f compose.public.yml "$@"
}
public config --quiet
public up -d --wait db
```

Если конфигурация корректна, `public config --quiet` ничего не выводит, а
`public up` ждёт, пока PostgreSQL будет готов принимать подключения.

### 4.2. Создать роли в новой БД

`cashcraft_migrate` владеет БД и создаёт таблицы при миграциях. `cashcraft_auth`
и `cashcraft_ledger` подключаются при работе приложения и получат права только
на свои таблицы. Роль `postgres` используется здесь для настройки прав.

Откройте `psql` из Bash:

```bash
public exec db psql -v ON_ERROR_STOP=1 -U postgres -d cashapp
```

В приглашении `psql` выполните команды ниже. На каждой команде `\password`
введите пароль дважды. Для Auth и Ledger используйте пароли из `.env.public`,
для `cashcraft_migrate` — отдельно сохранённый пароль. Команда `\q` вернёт в Bash.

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

### 4.3. Применить миграции

Соберите образ с Goose. Go нужен только на первом этапе сборки образа; команда
выполняется в Bash на VM и не требует установки Go на хосте:

```bash
docker build --tag cashcraft-goose:3.29.0 - <<'DOCKERFILE'
FROM golang:1.26-bookworm AS build
RUN CGO_ENABLED=0 go install github.com/pressly/goose/v3/cmd/goose@v3.29.0

FROM postgres:18-alpine
COPY --from=build /go/bin/goose /usr/local/bin/goose
ENTRYPOINT ["/bin/sh"]
DOCKERFILE
```

Одноразовый контейнер Goose использует сеть контейнера `db`: поэтому адрес БД
для него — `127.0.0.1`, а публиковать порт PostgreSQL на VM не нужно. Goose
применяет миграции Ledger, затем Auth, у каждого свой журнал версий. При запросе
введите пароль `cashcraft_migrate`.

```bash
(
  set -e
  read -rsp 'Пароль cashcraft_migrate: ' migration_password
  printf '\n'
  export GOOSE_DRIVER=postgres
  export GOOSE_DBSTRING="postgres://cashcraft_migrate:${migration_password}@127.0.0.1:5432/cashapp?sslmode=disable"
  unset migration_password
  db_container=$(public ps -q db)

  docker run --rm --network "container:$db_container" \
    --env GOOSE_DRIVER --env GOOSE_DBSTRING \
    --mount "type=bind,src=$PWD/ledger/migrations,dst=/ledger,readonly" \
    --mount "type=bind,src=$PWD/auth/migrations,dst=/auth,readonly" \
    cashcraft-goose:3.29.0 -ec '
      goose -dir /ledger -table goose_db_version up
      goose -dir /auth -table goose_db_version_auth up
    '
)
```

Продолжайте, когда Goose сообщил об успешных миграциях для обоих сервисов.
Пароль миграций не остаётся в текущей оболочке и не передаётся приложениям.

### 4.4. Выдать права и запустить приложения

Следующий блок выполняется в Bash. Он передаёт SQL в `psql` и выдаёт права на
таблицы, которые только что создал Goose:

```bash
public exec -T db psql -v ON_ERROR_STOP=1 -U postgres -d cashapp <<'SQL'
GRANT USAGE ON SCHEMA auth TO cashcraft_auth;
GRANT SELECT, INSERT ON auth.accounts TO cashcraft_auth;
GRANT SELECT, INSERT, UPDATE ON public.ledger_accounts, public.budgets TO cashcraft_ledger;
GRANT SELECT, INSERT ON public.expenses TO cashcraft_ledger;
SQL
```

Если все команды `GRANT` выполнены, загрузите образ Caddy и запустите стек:

```bash
public pull caddy
public up -d --build --wait
public ps
```

В `public ps` Caddy должен быть запущен, а PostgreSQL, Auth, Ledger и Gateway —
в состоянии `healthy`. Готовность контейнеров ещё не означает, что Caddy успел
получить сертификат: HTTPS проверяется отдельно в следующем разделе.

При обновлении повторно примените миграции, затем выполните `public up -d --build --wait`.
Для остановки используйте `public down`: тома PostgreSQL и Caddy сохранятся.

## 5. Проверка с внешней машины

### 5.1. Проверить HTTPS и защиту API

Выполните команды с другой машины, например с ноутбука. Нужен `curl` с системным
хранилищем доверенных сертификатов. Подставьте IPv4 VM и запускайте без `-k`,
чтобы `curl` проверил доверие к сертификату и его соответствие IP.

```bash
base=https://136.234.171.86
curl -fsS --max-time 10 -w '\n' "$base/ping"  # pong
curl -sS --max-time 10 -o /dev/null -w '%{http_code}\n' \
  "$base/api/transactions"          # 401
```

`pong` подтверждает, что HTTPS работает и Caddy достучался до Gateway. `401`
означает, что Gateway не отдаёт данные без токена.

### 5.2. Проверить регистрацию и вход

В той же сессии Bash на внешней машине запустите следующий блок. Нужен `jq`
(на Ubuntu: `sudo apt install -y jq`). Введите новый логин длиной 3–64 символа
(латинские буквы, цифры, `.`, `_`, `-`) и пароль длиной 12–128 символов.
Блок сначала регистрирует аккаунт, затем проверяет вход, не печатая токен.
Ожидаемый результат — две строки `true`.

```bash
(
  set -e -o pipefail
  read -rp 'Новый логин: ' username
  read -rsp 'Пароль: ' password
  printf '\n' >&2
  auth_request() {
    printf '%s\n' "$username" "$password" |
      jq -Rn '[inputs] | {username: .[0], password: .[1]}' |
      curl -fsS --max-time 10 -H 'Content-Type: application/json' \
        --data-binary @- "$base/api/auth/$1"
  }
  auth_request register | jq -e 'has("id")'
  auth_request login | jq -e '.token_type == "Bearer" and (.access_token | length > 0)'
)
```

Для подключения из [Google Таблиц](../google-sheets/README.md#подключиться-и-отправить-данные)
используйте тот же `https://<IPv4>`, логин и пароль. Если аккаунт уже создан,
повторно регистрировать его не нужно.

### 5.3. Где искать ошибку

- **Таймаут или ошибка сертификата:** проверьте IPv4, доступность `80` и `443`,
  затем на VM выполните `public logs --tail=50 caddy`. Первый выпуск сертификата
  может занять некоторое время.
- **`502` или ошибка регистрации/входа:** на VM выполните `public ps` и
  `public logs --tail=50 gateway auth ledger db`.
- **Доступен внутренний порт:** в `public ps` только у Caddy должны быть
  публикации с `->`. Из внешней сети порты `8080`, `5432`, `50051`, `50052` и
  `6379` должны быть недоступны.
