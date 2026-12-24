# Desarrollo

Requisitos: Go 1.26+ y Docker (o un PostgreSQL 16+ propio).

```bash
make db        # PostgreSQL local
make api       # API en http://localhost:8080 (aplica las migraciones al arrancar)
make test      # pruebas; las de integración usan TEST_DATABASE_URL
make lint
make security
```

Las pruebas de integración crean una base propia por prueba (`galeno_t_…`), la migran y la borran al terminar, así los paquetes corren en paralelo sin pisarse. `TEST_DATABASE_URL` apunta a una base existente (por ejemplo `galeno_test`) con un rol que pueda crear bases (`ALTER ROLE galeno CREATEDB`). Sin esa variable, esas pruebas se saltan y las demás corren.

## Estructura

| Ruta | Contenido |
| --- | --- |
| `cmd/galeno` | Binario: configuración, migraciones y servidor HTTP con apagado ordenado |
| `internal/platform/config` | Variables de entorno, validadas al arrancar (estrictas en producción) |
| `internal/platform/database` | Pool de PostgreSQL y migraciones embebidas bajo advisory lock |
| `internal/platform/audit` | Bitácora de accesos encadenada: registrar en la transacción y verificar |
| `internal/platform/testdb` | Base propia y migrada para cada prueba de integración |
| `internal/platform/httpx` | Errores RFC 9457, JSON estricto, ID de petición, middleware |
| `internal/server` | Router, rutas de operación y montaje de los módulos |
| `internal/modules/<nombre>` | Un paquete por módulo (desde la fase 1) |
| `internal/architecture_test.go` | Fronteras entre plataforma y módulos |
| `openapi.yaml` | Contrato de la API; `TestOpenAPIMatchesRoutes` lo compara con el router |

## Variables de entorno

| Variable | Por defecto | Notas |
| --- | --- | --- |
| `ADDR` / `PORT` | `:8080` | |
| `DATABASE_URL` | local sin TLS | En producción exige `sslmode=require` o `verify-full` |
| `CORS_ORIGINS` | `http://localhost:5173` | En producción solo `https://` |
| `APP_ENV` | `development` | `production` activa las validaciones estrictas |
