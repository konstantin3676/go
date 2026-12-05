# Развёртывание CashCraft на Linux VM

Чек-лист для одной VM: Ubuntu 24.04 LTS (x86-64; также подходит Ubuntu 22.04 LTS),
2 vCPU, 2 ГБ RAM, 20 ГБ диска и один публичный IPv4. Нужен SSH-пользователь с
`sudo` и настроенным ключом. На VM будут работать PostgreSQL, Ledger и Gateway.

## 1. Настройте сетевые правила и подключитесь

В панели провайдера привяжите к VM сетевой экран (security group). Разрешите
входящий TCP `22` с вашего публичного IP и TCP `8080` с публичного IP машины,
с которой будете проверять API. Для одного IPv4 указывайте источник как `/32`.
Остальные входящие порты оставьте закрытыми. Исходящий доступ нужен для установки
пакетов, скачивания образов и клонирования репозитория.

Из портов приложения через публичный IP доступен только HTTP Gateway на `8080`: PostgreSQL на `5432`
привязан к `127.0.0.1` для Goose, а gRPC Ledger на `50051` слушает внутри сети
Compose. Учебный HTTP API работает без TLS и аутентификации, поэтому `8080`
в этом сценарии открыт только проверяющим IP.

```bash
VM_IP=203.0.113.10  # замените на публичный IPv4 VM
ssh ubuntu@"$VM_IP" # подставьте своё имя пользователя, если оно отличается
```

## 2. Установите Docker, Compose, Make, Go и Goose

Команды на VM, в Bash:

```bash
sudo apt-get update
sudo apt-get install -y ca-certificates curl git make
sudo install -m 0755 -d /etc/apt/keyrings
sudo curl -fsSL https://download.docker.com/linux/ubuntu/gpg -o /etc/apt/keyrings/docker.asc
sudo chmod a+r /etc/apt/keyrings/docker.asc
. /etc/os-release
printf 'deb [arch=%s signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/ubuntu %s stable\n' \
  "$(dpkg --print-architecture)" "$VERSION_CODENAME" \
  | sudo tee /etc/apt/sources.list.d/docker.list >/dev/null
sudo apt-get update
sudo apt-get install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
sudo systemctl enable --now docker
sudo usermod -aG docker "$USER"
```

Выйдите из SSH (`exit`) и подключитесь снова, чтобы применилось членство в группе
`docker`. Затем выполните:

```bash
docker version
docker compose version

curl -fsSLO https://go.dev/dl/go1.27.4.linux-amd64.tar.gz
printf '%s  %s\n' 7226736c2339719cda28fbf3a54d71aa63bcefe376e98cef00034268dab24840 \
  go1.27.4.linux-amd64.tar.gz | sha256sum -c - && \
  sudo tar -C /usr/local -xzf go1.27.4.linux-amd64.tar.gz
export PATH="/usr/local/go/bin:$PATH"
go version
go install -p 1 github.com/pressly/goose/v3/cmd/goose@v3.29.0
"$(go env GOPATH)/bin/goose" -version
```

В следующих SSH-сеансах добавьте `/usr/local/go/bin` в `PATH` перед запуском
миграций или сохраните этот `export` в `~/.profile`.

## 3. Клонируйте репозиторий, примените миграции и запустите стек

Клонируйте ветку, в которую опубликованы коммиты Homework 12. Пример для `main`:

```bash
git clone --branch main https://github.com/konstantin3676/go.git cashcraft
cd cashcraft
cp .env.example .env
docker compose config --quiet
docker compose up -d --wait db
make migrate-up
make compose-up
docker compose ps
docker compose logs --tail=30 ledger gateway
```

Для чистой VM подходят значения `.env.example`: `DATABASE_URL` указывает Goose
на `127.0.0.1:5432`, `LEDGER_DATABASE_URL` указывает Ledger на `db:5432`,
`LEDGER_ADDR` по умолчанию — `ledger:50051`, `REQUEST_TIMEOUT=2s`.
Если изменили `GATEWAY_HOST_PORT`, обновите правило сетевого экрана и URL проверки.
При успешном запуске в логах есть `Ledger gRPC server listening on :50051` и
`Gateway connected to Ledger at ledger:50051`.

## 4. Проверьте работу через публичный IP

Из терминала **на машине вне VM**, с разрешённого IP:

```bash
VM_IP=203.0.113.10  # замените на публичный IPv4 VM
BASE_URL="http://$VM_IP:8080"
curl -fsS --max-time 10 "$BASE_URL/ping"; printf '\n'
curl -fsS --max-time 10 "$BASE_URL/api/transactions"
curl -fsS --max-time 10 "$BASE_URL/api/reports/summary?from=2025-09-01&to=2025-09-30"
```

Ожидаются `pong`, `[]` и `{}` на свежей БД. Два запроса к `/api/*` проверяют
цепочку Gateway → gRPC Ledger → PostgreSQL. Проверки записи и ошибок описаны
в [корневом README](../README.md#быстрая-проверка-api).

На VM из каталога `cashcraft` команда `make logs` показывает логи Gateway и
PostgreSQL, а `docker compose logs -f ledger` — логи Ledger. Для остановки
используйте `make compose-down`; том с данными сохранится.
