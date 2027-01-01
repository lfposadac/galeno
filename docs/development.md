# Desarrollo

Requisitos: Go 1.26+, Node 22+ y Docker (o un PostgreSQL 16+ propio).

```bash
make db        # PostgreSQL local
make api       # API en http://localhost:8080 (aplica las migraciones al arrancar)
make test      # pruebas; las de integración usan TEST_DATABASE_URL
make lint
make security
```

Las pruebas de integración crean una base propia por prueba (`galeno_t_…`), la migran y la borran al terminar, así los paquetes corren en paralelo sin pisarse. `TEST_DATABASE_URL` apunta a una base existente (por ejemplo `galeno_test`) con un rol que pueda crear bases (`ALTER ROLE galeno CREATEDB`). Sin esa variable, esas pruebas se saltan y las demás corren.

## Primera instalación

`bootstrap` crea la institución, la primera sede y la cuenta de administración del sistema (solo funciona con la base vacía). El NIT va sin dígito de verificación, que se valida aparte:

```bash
printf 'una frase larga de prueba\n' | go run ./cmd/galeno bootstrap \
  -institution "Clínica de Prueba" -nit 900123456 -dv 8 -kind private \
  -site-code SEDE-1 -site-name "Sede principal" -municipality 05001 \
  -email admin@clinica.example -name "Administración"
```

Después, esa cuenta crea al personal y le asigna roles por sede con `POST /v1/users` y `POST /v1/users/{id}/roles`.

El primer ingreso pide configurar la app de autenticación (Google Authenticator, Authy, 1Password…): `POST /v1/auth/login` → `POST /v1/auth/mfa/setup` → `POST /v1/auth/mfa/verify`.

## Consola web

La consola (`web/`) es React 19 + TypeScript + Vite. En desarrollo llama a la API por el mismo origen: Vite redirige `/v1` a `:8080`.

```bash
make web            # http://localhost:5173 (con la API corriendo)
make web-check      # tipos generados al día, lint, pruebas unitarias y build
make e2e            # Playwright contra una API real con base nueva (scripts/e2e-api.sh)
```

- **Contrato primero:** los tipos salen de `openapi.yaml` con `npm run api-types` (en `web/`); CI falla si `src/api/schema.d.ts` no está al día.
- **Sesión:** los tokens viven solo en memoria y la sesión se cierra tras 15 minutos sin actividad; recargar la página pide entrar otra vez. Varias peticiones que reciben 401 a la vez comparten una sola renovación, porque el refresh token rota y reutilizarlo revoca la familia.
- **Textos:** todo texto visible va en `t('texto en español')` con su traducción en `src/i18n/en.ts`; una prueba falla si falta o sobra alguna.
- **Sin terceros:** ni analítica, ni fuentes ni CDN; la CSP de `index.html` solo permite el mismo origen. ESLint prohíbe `localStorage`/`sessionStorage` y el `fetch` directo fuera del cliente de la API.

## Estructura

| Ruta | Contenido |
| --- | --- |
| `cmd/galeno` | Binario: configuración, migraciones y servidor HTTP con apagado ordenado |
| `internal/platform/config` | Variables de entorno, validadas al arrancar (estrictas en producción) |
| `internal/platform/database` | Pool de PostgreSQL y migraciones embebidas bajo advisory lock |
| `internal/platform/audit` | Bitácora de accesos encadenada: registrar en la transacción y verificar |
| `internal/platform/testdb` | Base propia y migrada para cada prueba de integración |
| `internal/platform/security` | Argon2id, JWT Ed25519, AES-256-GCM y TOTP (probado con los vectores de la RFC 6238) |
| `web/` | Consola: `src/api` (cliente tipado y sesión), `src/auth`, `src/patients`, `src/i18n`; pruebas e2e en `e2e/` |
| `internal/modules/interop` | RDA en FHIR R4: armado puro (`Assemble`), copia inmutable en `interop.documents` y envío con reintentos |
| `internal/platform/outbox` | Outbox transaccional: encolar en la transacción de origen y despachar con `FOR UPDATE SKIP LOCKED` y backoff |
| `internal/modules/records` | Historia clínica: notas en borrador, firma, correcciones y diagnósticos CIE-10 |
| `internal/modules/encounters` | Profesionales, atenciones, equipo tratante, relación de cuidado y acceso de emergencia |
| `internal/modules/patients` | Índice maestro de pacientes, historia de cambios y autorizaciones de datos |
| `internal/testkit` | Instalación completa para las pruebas de los módulos (sesiones reales con TOTP) |
| `internal/modules/access` | Roles por sede, permisos, administración de usuarios y sedes, consulta de la bitácora |
| `internal/modules/identity` | Inicio de sesión en dos pasos, sesiones y `/v1/me` |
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
| `JWT_PRIVATE_KEY` | temporal en desarrollo | Semilla Ed25519 en base64 (`openssl rand -base64 32`); obligatoria en producción |
| `MFA_KEY` | fija de desarrollo | Clave AES-256 en base64 para los secretos TOTP; obligatoria en producción |
| `RDA_ENDPOINT` | vacía | URL base del servidor FHIR que recibe el RDA (`POST {base}/Bundle`). Vacía, el RDA se arma y se guarda en `interop.documents` sin enviarse. En producción solo `https://` |
| `VIEWER_URL` | vacía | Plantilla del visor DICOMweb del PACS con `{study}` donde va el StudyInstanceUID (por ejemplo `https://pacs.ejemplo/viewer?StudyInstanceUIDs={study}`). Vacía, la consola no ofrece abrir las imágenes. En producción solo `https://` |
| `RDA_TOKEN` | vacía | Credencial Bearer para ese servidor; nunca se registra |
