#!/usr/bin/env bash
# Выполняется на новом сервере. Миграция со старого сервера — отдельная
# одноразовая операция, deploy/migrate-postgres-to-sqlite.sh.

set -euo pipefail

: "${DEPLOY_DIR:?не задан DEPLOY_DIR}"
: "${PROJECT:?не задан PROJECT}"
: "${APP_PORT:?не задан APP_PORT}"

cd "$DEPLOY_DIR"
COMPOSE_FILE_PATH="$DEPLOY_DIR/docker-compose.yml"
ENV_FILE="$DEPLOY_DIR/.env"

for file in "$COMPOSE_FILE_PATH" "$ENV_FILE"; do
  if [ ! -f "$file" ]; then
    echo "ОШИБКА: нет файла $file" >&2
    exit 1
  fi
done

compose() {
  docker compose -p "$PROJECT" -f "$COMPOSE_FILE_PATH" --project-directory "$DEPLOY_DIR" --env-file "$ENV_FILE" "$@"
}

http_status() {
  if command -v curl >/dev/null 2>&1; then
    curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:${APP_PORT}/health"
    return
  fi

  local status_line
  exec 3<>"/dev/tcp/127.0.0.1/${APP_PORT}" || return 1
  printf 'GET /health HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n' >&3
  IFS= read -r status_line <&3 || { exec 3<&- 3>&-; return 1; }
  exec 3<&- 3>&-
  set -- $status_line
  printf '%s' "${2:-}"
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
echo "--- последние строки лога приложения ---" >&2
compose logs --tail 80 web >&2

if [ "${ROLLBACK_ON_FAILURE:-false}" != "true" ]; then
  exit 1
fi
if [ -z "$previous_image" ]; then
  echo "Откатываться некуда: предыдущий образ неизвестен." >&2
  exit 1
fi

echo "==> ОТКАТ на $previous_image" >&2
cp -p "$backup_dir/docker-compose.yml" "$COMPOSE_FILE_PATH"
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
