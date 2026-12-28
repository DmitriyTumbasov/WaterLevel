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

`Release` собирает один distroless-образ с Go-бинарником. `Deploy production` вручную выкатывает SHA-тег на **новый сервер** и управляет только контейнером приложения и SQLite volume. Пароль PostgreSQL для выката не нужен.
