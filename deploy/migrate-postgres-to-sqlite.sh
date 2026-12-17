#!/usr/bin/env bash
# Запускается с машины администратора, у которой настроен SSH-доступ
# к обоим серверам. Данные передаются напрямую через pipe, без локального CSV.

set -euo pipefail

: "${OLD_SSH:?задайте OLD_SSH, например deploy@old.example.com}"
: "${NEW_SSH:?задайте NEW_SSH, например deploy@new.example.com}"
: "${NEW_IMAGE:?задайте NEW_IMAGE с SHA-тегом нового Go-образа}"

OLD_PROJECT="${OLD_PROJECT:-waterlevel-production}"
OLD_DEPLOY_DIR="${OLD_DEPLOY_DIR:-/opt/waterlevel/production}"
NEW_PROJECT="${NEW_PROJECT:-waterlevel-production}"
NEW_DEPLOY_DIR="${NEW_DEPLOY_DIR:-/opt/waterlevel/production}"

for value in "$OLD_PROJECT" "$OLD_DEPLOY_DIR" "$NEW_PROJECT" "$NEW_DEPLOY_DIR" "$NEW_IMAGE"; do
  case "$value" in
    *"'"*)
      echo "ОШИБКА: параметры не должны содержать одинарную кавычку" >&2
      exit 1
      ;;
  esac
done

old_command="docker compose -p '$OLD_PROJECT' -f '$OLD_DEPLOY_DIR/docker-compose.yml' --project-directory '$OLD_DEPLOY_DIR' exec -T postgres psql --no-psqlrc -v ON_ERROR_STOP=1 -U waterlevel -d waterlevel -c \"COPY (SELECT id, station_id, station_name, level, observed_at, latitude, longitude, created_at FROM water_level_measurements ORDER BY id) TO STDOUT WITH (FORMAT CSV, HEADER true);\""
new_command="docker run --rm -i -v '${NEW_PROJECT}_sqlite-data:/data' -e DATABASE_PATH=/data/waterlevel.db '$NEW_IMAGE' import-postgres-csv -"

echo "==> Проверяем PostgreSQL на старом сервере"
ssh -o BatchMode=yes "$OLD_SSH" \
  "docker compose -p '$OLD_PROJECT' -f '$OLD_DEPLOY_DIR/docker-compose.yml' --project-directory '$OLD_DEPLOY_DIR' ps --status running -q postgres | grep -q ."

echo "==> Проверяем Go-образ на новом сервере"
ssh -o BatchMode=yes "$NEW_SSH" "docker image inspect '$NEW_IMAGE' >/dev/null"

echo "==> Переносим данные: $OLD_SSH → $NEW_SSH"
ssh -o BatchMode=yes "$OLD_SSH" "$old_command" \
  | ssh -o BatchMode=yes "$NEW_SSH" "$new_command"

echo "OK: импорт завершён. Повторный запуск пропустит уже перенесённые станцию и момент наблюдения."
