#!/usr/bin/env bash
# Levanta la API para las pruebas e2e de la consola contra una base nueva con
# datos ficticios. Uso: scripts/e2e-api.sh  (queda en segundo plano; ver api.log)
set -euo pipefail
ADMIN_URL=${ADMIN_URL:-postgres://galeno:galeno@localhost:5432/postgres?sslmode=disable}
export DATABASE_URL=${E2E_DATABASE_URL:-postgres://galeno:galeno@localhost:5432/galeno_e2e?sslmode=disable}

psql "$ADMIN_URL" -qc 'DROP DATABASE IF EXISTS galeno_e2e WITH (FORCE)' -c 'CREATE DATABASE galeno_e2e'
go build -o /tmp/galeno-e2e ./cmd/galeno
echo 'frase larga de prueba 2026' | /tmp/galeno-e2e bootstrap -institution "Clínica de Prueba" -nit 900123456 -dv 8 \
  -kind private -site-code SEDE-1 -site-name "Sede principal" -municipality 05001 \
  -email admin@clinica.example -name "Administración" >/dev/null
/tmp/galeno-e2e > api.log 2>&1 &
for _ in $(seq 1 50); do
  curl -fs http://localhost:8080/healthz >/dev/null 2>&1 && exit 0
  sleep 0.2
done
echo "la API no respondió; ver api.log" >&2
exit 1
