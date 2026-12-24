# AGENTS.md

Guía para agentes de IA (Claude Code, Codex, Cursor…) que trabajan en Galeno.

## Qué es

Sistema de información hospitalaria para Colombia, proyecto de portafolio con datos ficticios. Monolito modular en Go sobre PostgreSQL con consola React + TypeScript. Arquitectura en [docs/architecture.md](docs/architecture.md); normas que aplican en [docs/normativa.md](docs/normativa.md).

## Reglas que no se rompen

1. **Datos ficticios:** nunca se agregan datos de pacientes reales, ni siquiera anonimizados, en código, pruebas, semillas o capturas.
2. **Acceso a la historia clínica:** toda lectura o escritura clínica verifica rol **y** relación de cuidado en el servidor, y queda en la bitácora de accesos. Los IDs del cliente nunca bastan para autorizar.
3. **Historia inmutable:** un registro clínico firmado no se actualiza ni se borra; se corrige con una versión nueva que apunta a la anterior.
4. **Nada clínico en logs, métricas ni errores:** solo identificadores.
5. **Fronteras de módulo:** un módulo usa a otro por su interfaz Go, nunca leyendo sus tablas; `internal/architecture_test.go` lo verifica.
6. **Hacia afuera, outbox:** nada se envía al Ministerio, la DIAN, un pagador o un laboratorio fuera de la transacción que lo originó.
7. **Normas como datos:** códigos (CIE, CUPS, CUM), reglas de RIPS y listados de medicamentos son tablas versionadas; cada registro guarda la versión que usó.
8. **Dinero en `numeric`** y totales calculados por la base.
9. **Migraciones:** archivo nuevo numerado; nunca editar uno aplicado.
10. **Contrato primero:** `openapi.yaml` se escribe antes que la ruta y una prueba falla si no coinciden. Los tipos de la consola se generan.
11. **Pruebas:** toda funcionalidad nueva con prueba de integración contra PostgreSQL real, incluida una que intente el acceso indebido (otro rol, otro paciente, otra sede).
12. **Seguridad:** secretos solo por variables de entorno; un control nuevo o cambiado actualiza `docs/threat-model.md`.
13. **Normativa:** si un cambio depende de una norma, se verifica en la fuente oficial y se actualiza `docs/normativa.md` con su enlace y la fecha.
14. **Idiomas:** interfaz en español e inglés; código e identificadores en inglés; documentación en español.
15. **PRs pequeños** con commits convencionales y sus pruebas.

## Al terminar

Reporta qué cambió, qué pruebas corriste y su resultado, y lo que no pudiste verificar.
