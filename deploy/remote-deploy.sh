#!/usr/bin/env bash
# Выполняется на новом сервере. Миграция со старого сервера — отдельная
# одноразовая операция, deploy/migrate-postgres-to-sqlite.sh.

set -euo pipefail

: "${DEPLOY_DIR:?не задан DEPLOY_DIR}"
: "${PROJECT:?не задан PROJECT}"
: "${APP_DOMAIN:?не задан APP_DOMAIN}"

cd "$DEPLOY_DIR"
COMPOSE_FILE_PATH="$DEPLOY_DIR/docker-compose.yml"
CADDYFILE_PATH="$DEPLOY_DIR/Caddyfile"
ENV_FILE="$DEPLOY_DIR/.env"

for file in "$COMPOSE_FILE_PATH" "$CADDYFILE_PATH" "$ENV_FILE"; do
  if [ ! -f "$file" ]; then
    echo "ОШИБКА: нет файла $file" >&2
    exit 1
  fi
done

if ! command -v curl >/dev/null 2>&1; then
  echo "ОШИБКА: для HTTPS smoke-теста нужен curl" >&2
  exit 1
fi

compose() {
  docker compose -p "$PROJECT" -f "$COMPOSE_FILE_PATH" --project-directory "$DEPLOY_DIR" --env-file "$ENV_FILE" "$@"
}

http_status() {
  curl -s -o /dev/null -w '%{http_code}' \
    --resolve "${APP_DOMAIN}:443:127.0.0.1" \
    "https://${APP_DOMAIN}/health"
}

wait_for_health() {
  local attempts="$1" attempt code
  for attempt in $(seq 1 "$attempts"); do
    code=$(http_status || true)
    if [ "$code" = "200" ]; then
      echo "OK: /health ответил 200 с попытки ${attempt}"
      return 0
    fi
    echo "попытка ${attempt}: код ${code:-нет ответа}"
    sleep 5
  done
  return 1
}

target_image=$(grep -E '^APP_IMAGE=' "$ENV_FILE" | cut -d= -f2- || true)
if [ -z "$target_image" ]; then
  echo "ОШИБКА: APP_IMAGE не задан в $ENV_FILE" >&2
  exit 1
fi

previous_image=""
if running_id=$(compose ps -q web 2>/dev/null) && [ -n "$running_id" ]; then
  previous_image=$(docker inspect --format '{{.Config.Image}}' "$running_id" 2>/dev/null || true)
fi

backup_dir="$DEPLOY_DIR/backups/$(date -u +%Y%m%dT%H%M%SZ)"
mkdir -m 700 -p "$backup_dir"
cp -p "$COMPOSE_FILE_PATH" "$backup_dir/docker-compose.yml"
cp -p "$CADDYFILE_PATH" "$backup_dir/Caddyfile"
cp -p "$ENV_FILE" "$backup_dir/.env"
chmod 600 "$backup_dir/.env"

echo "==> Каталог выката: $(pwd), пользователь $(id -un)"
echo "==> Целевой образ: $target_image"
if [ -n "$previous_image" ]; then
  echo "==> Сейчас работает: $previous_image"
else
  echo "==> Работающего web-контейнера нет, это первый выкат"
fi

echo "==> Тянем образ из реестра"
compose pull

echo "==> Поднимаем сервисы"
compose up -d --remove-orphans

echo "==> Smoke-тест: ждём ответ /health"
if wait_for_health 30; then
  docker image prune -f >/dev/null 2>&1 || true
  exit 0
fi

echo "ОШИБКА: /health не ответил 200 за 150 секунд" >&2
echo "--- состояние контейнеров ---" >&2
compose ps >&2
echo "--- последние строки логов ---" >&2
compose logs --tail 80 caddy web >&2

if [ "${ROLLBACK_ON_FAILURE:-false}" != "true" ]; then
  exit 1
fi
if [ -z "$previous_image" ]; then
  echo "Откатываться некуда: предыдущий образ неизвестен." >&2
  exit 1
fi

echo "==> ОТКАТ на $previous_image" >&2
cp -p "$backup_dir/docker-compose.yml" "$COMPOSE_FILE_PATH"
cp -p "$backup_dir/Caddyfile" "$CADDYFILE_PATH"
cp -p "$backup_dir/.env" "$ENV_FILE"
chmod 600 "$ENV_FILE"
compose up -d --remove-orphans

echo "==> Проверяем живость после отката" >&2
if wait_for_health 24; then
  echo "Откат удался: сервис работает на прежнем образе. Выкат считается неуспешным." >&2
else
  echo "ОТКАТ НЕ ПОМОГ: сервис не отвечает и на прежнем образе. Нужно вмешательство." >&2
fi
exit 1
