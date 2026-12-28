# WaterLevel

Сервис на Go и SQLite:

- периодически забирает данные из внешнего источника;
- сохраняет только станцию `76556` (Киров);
- добавляет запись, только если `dt + tm` новее последней записи этой станции;
- отдаёт историю через HTTP API и показывает график на встроенной статической странице.

## Запуск

```bash
docker compose up --build
```

Приложение доступно на `http://localhost:8080`. SQLite-файл хранится в named volume `sqlite-data`.

Локально без Docker нужен Go 1.25:

```bash
export SOURCE_URL='https://pogoda43.ru/wp-content/themes/kcgms/framework/gidromet/get_cur_water.php?tp=water_level'
go run .
```

## Проверки

```bash
go mod download
go vet ./...
go test ./...
go build ./...
```

Форматирование:

```bash
gofmt -w main.go internal
```

## Конфигурация

| Переменная | По умолчанию | Назначение |
|---|---|---|
| `LISTEN_ADDR` | `:8080` | Адрес HTTP-сервера |
| `DATABASE_PATH` | `data/waterlevel.db`; в образе `/data/waterlevel.db` | Путь к SQLite-файлу |
| `SOURCE_URL` | нет, обязательна | URL внешнего источника |
| `STATION_ID` | `76556` | Идентификатор станции |
| `COLLECT_INTERVAL_MINUTES` | `60` | Период опроса |
| `REQUEST_TIMEOUT_SECONDS` | `20` | Таймаут ответа источника |

Production workflow задаёт опрос каждые 15 минут. Открытая страница обновляет данные из API каждую минуту; ручная кнопка дополнительно запускает опрос источника.

## HTTP API

| Метод | Путь | Назначение |
|---|---|---|
| GET | `/health` | Проверка HTTP-сервиса и SQLite |
| GET | `/api/water-level/latest` | Последнее измерение; `404`, если записей нет |
| GET | `/api/water-level/history?from=&to=` | История, границы необязательны |
| POST | `/api/water-level/collect` | Немедленный опрос; `502`, если источник недоступен |

Ручной сбор:

```bash
curl -X POST http://localhost:8080/api/water-level/collect
```

## Перенос данных на новый сервер

Новый сервер разворачивается независимо от старого. Сначала выкатывается Go-образ и проверяется `/health`, затем выполняется одноразовый перенос. PostgreSQL на старом сервере при этом не изменяется.

С машины с SSH-доступом к обоим серверам:

```bash
OLD_SSH=deploy@old-server \
NEW_SSH=deploy@new-server \
NEW_IMAGE=ghcr.io/dmitriytumbasov/waterlevel:<SHA> \
bash deploy/migrate-postgres-to-sqlite.sh
```

По умолчанию скрипт использует на обоих серверах проект `waterlevel-production` и каталог `/opt/waterlevel/production`. Их можно переопределить переменными `OLD_PROJECT`, `OLD_DEPLOY_DIR`, `NEW_PROJECT`, `NEW_DEPLOY_DIR`.

Скрипт:

1. проверяет PostgreSQL на старом сервере и наличие образа на новом;
2. выполняет `COPY ... TO STDOUT` через `psql` в старом контейнере;
3. передаёт CSV по SSH напрямую в `waterlevel import-postgres-csv -` на новом сервере;
4. вставляет записи одной транзакцией и пропускает дубликаты по `(station_id, observed_at)`.

Импорт можно повторять. Если новый сервер уже собрал свежие измерения, они сохраняются; внутренние SQLite ID назначаются заново. Пароль PostgreSQL и промежуточный локальный CSV не нужны.

После проверки истории старый web-контейнер можно остановить. Старый PostgreSQL и его volume стоит сохранить как резервную копию до отдельной проверки.

## Деплой

`Release` собирает один distroless-образ с Go-бинарником. `Deploy production` вручную выкатывает SHA-тег на **новый сервер**. Пароль PostgreSQL для выката не нужен.

### Caddy и HTTPS

Production-конфигурация включает два сервиса:

- `web` — Go-приложение и SQLite; его порт `8080` доступен только во внутренней Docker-сети;
- `caddy` — принимает внешние запросы на TCP-портах `80` и `443`, перенаправляет HTTP на HTTPS и проксирует запросы к `web:8080`.

Настройки проксирования находятся в `deploy/Caddyfile`. Caddy автоматически получает и продлевает сертификат Let’s Encrypt. Сертификаты и внутренняя конфигурация хранятся в named volumes `caddy-data` и `caddy-config`; эти volumes нужно сохранять при обновлениях и откатах.

Workflow доставляет на сервер `docker-compose.yml`, `Caddyfile` и `.env`. После запуска он проверяет `https://$APP_DOMAIN/health` через локальный HTTPS-порт сервера, включая проверку сертификата. При неуспешном smoke-тесте предусмотрен автоматический откат Go-образа. CI проверяет синтаксис production Compose и Caddyfile.

**Домен обязателен для этой конфигурации.** Без `APP_DOMAIN` workflow остановится до выката. Вариант доступа только по IP без HTTPS в этой конфигурации не используется.

### Подготовка к первому выкату

1. Выбрать домен, например `water.example.com`, и создать A-запись на IPv4-адрес нового сервера. AAAA-запись добавлять только при настроенном IPv6.
2. Дождаться применения DNS и открыть на сервере входящие TCP-порты `80` и `443`. Оба порта нужны Caddy для проверки домена, выпуска сертификата и редиректа на HTTPS.
3. В репозитории открыть **Settings → Environments → production → Environment variables** и создать переменную:
   ```text
   APP_DOMAIN=water.example.com
   ```
   Указать реальный домен без `https://`, порта и пути. Это обычная переменная окружения, не secret. Прежние SSH-секреты production остаются необходимы.
4. Убедиться, что на сервере установлены Docker Compose и `curl`.

### Выкат, проверка и откат

1. После попадания изменений в `main` дождаться завершения workflow `Release` и публикации SHA-тега образа.
2. Запустить **Actions → Deploy production**, указать SHA-тег в `image_tag` либо оставить поле пустым для текущей вершины `main`, затем подтвердить выкат в окружении `production`.
3. При первом запуске Caddy выпустит сертификат. Workflow завершится успешно только после ответа `200` от HTTPS health-проверки.
4. Проверить `https://<домен>/health` и открыть `https://<домен>/` в браузере.

Посмотреть состояние и логи на сервере:

```bash
cd /opt/waterlevel/production
docker compose -p waterlevel-production --env-file .env ps
docker compose -p waterlevel-production --env-file .env logs --tail 100 caddy
docker compose -p waterlevel-production --env-file .env logs --tail 100 web
```

Последующие обновления выполняются тем же workflow. Для ручного отката запустить `Deploy production` с предыдущим SHA-тегом. Не удалять `caddy-data`, `caddy-config` и `sqlite-data`: в них хранятся сертификаты, состояние Caddy и история измерений.

Локальный запуск по-прежнему использует `http://localhost:8080` без Caddy и не требует домена.
