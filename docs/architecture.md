# Arquitectura

## Resumen

Galeno es un **monolito modular en Go** sobre **una sola base PostgreSQL**, con una consola web en **React + TypeScript**. Hacia afuera habla los estándares del sector: **HL7 FHIR R4** para el Resumen Digital de Atención (RDA), **HL7 v2** con los equipos y sistemas de laboratorio, **JSON RIPS** como soporte de la factura electrónica en salud y **UBL 2.1** para la DIAN a través de un proveedor tecnológico.

```
                 ┌──────────────────────── Galeno (un binario Go) ────────────────────────┐
 Consola React ──┤ HTTP API (OpenAPI 3.1)                                                   │
                 │                                                                          │
                 │  plataforma   pacientes   profesionales   admisiones   historia clínica  │
                 │  urgencias    hospitalización   laboratorio   farmacia   inventario      │
                 │  compras      facturación   glosas   cartera   contabilidad   legal      │
                 │                                                                          │
                 │  outbox ──► integraciones (workers en el mismo binario)                  │
                 └───────┬───────────────────────────────┬──────────────────────────────────┘
                         │                               │
                   PostgreSQL 16                ├─ IHCE MinSalud (FHIR R4, RDA)
              (un esquema por módulo)           ├─ Mecanismo Único de Validación FEV-RIPS
                                                ├─ Proveedor tecnológico DIAN (UBL 2.1)
                                                └─ Laboratorio / LIS (HL7 v2 sobre MLLP)
```

## Por qué un monolito modular

Los HIS que más se usan funcionan sobre una base de datos integrada: la historia clínica, las órdenes, la farmacia y la facturación comparten el mismo registro del paciente y la misma atención, y un error de sincronización entre servicios en salud no es un detalle técnico, es una orden de medicamento que no llega. Epic, el líder del mercado, es el ejemplo más conocido (ver [mercado.md](mercado.md)).

Galeno sigue esa idea con los límites de módulo que un equipo pequeño puede mantener:

- **Un binario y una transacción.** Admitir un paciente, abrir la atención, registrar la orden y generar el cargo ocurren en una transacción de PostgreSQL. No hay sagas ni consistencia eventual dentro del hospital.
- **Módulos con fronteras explícitas.** Cada módulo vive en `internal/modules/<nombre>/`, tiene su esquema en PostgreSQL y expone a los demás solo una interfaz Go. Una prueba de arquitectura impide que un módulo importe las entrañas de otro o lea tablas ajenas.
- **Hacia afuera, eventos.** Lo que sale del hospital (RDA, RIPS, factura, resultados) se escribe en una tabla `outbox` en la misma transacción y lo envía un worker con reintentos. Si el Ministerio o la DIAN no responden, la atención no se bloquea.

Separar en servicios queda como opción para el día en que un módulo tenga una carga o un equipo propio; la frontera ya está trazada. La decisión completa está en [ADR 0001](adr/0001-monolito-modular.md).

## Módulos

| Módulo | Responsabilidad | Fase |
| --- | --- | --- |
| `platform` | Configuración, base de datos y migraciones, autenticación con MFA, roles y permisos, auditoría, errores, OpenAPI | 1 |
| `patients` | Índice maestro de pacientes: tipos de documento colombianos, datos demográficos, contactos, autorizaciones de datos y foto (opcional, re-codificada sin metadatos) | 1 |
| `scheduling` | Consulta externa: servicios, consultorios, agendas por profesional, citas con reprogramación y asistencia, demanda insatisfecha e indicadores de oportunidad | 1 |
| `coverage` | Aseguramiento: entidades responsables de pago y afiliación del paciente con vigencia y tipo de usuario del RIPS; responde quién pagaba en una fecha | 1 |
| `practitioners` | Profesionales y su registro (ReTHUS), especialidades, sedes, agendas | 1 |
| `admissions` | Citas, admisiones por ámbito (consulta externa, urgencias, hospitalización), episodios de atención; número único de ingreso (`SEDE-AAAA-NNNNNN`, consecutivo por sede y año de Bogotá) y manilla con Code 128. Hoy vive en el paquete `encounters` | 1 |
| `records` | Historia clínica: anamnesis, examen, diagnósticos CIE-10, plan, notas, adjuntos; órdenes CUPS y fórmula médica firmadas, con anulación motivada; correcciones sin borrar. Usa el aseguramiento por su interfaz para el tipo de usuario de la fórmula | 1 |
| `interop` | RDA en FHIR R4 hacia la IHCE, terminologías, conversión y validación de recursos | 1 |
| `emergency` | Triage, atención inicial, observación, remisión. El triage vive hoy en el paquete `encounters` | 2 |
| `inpatient` | Camas y censo (hecho: unidades, estados de cama, estancias con traslados, egreso por trigger al cerrar la atención), órdenes médicas, evolución, kárdex y notas de enfermería, epicrisis | 2 |
| `lab` | Órdenes de laboratorio, toma de muestras, resultados y validación, HL7 v2 con el LIS | 3 |
| `pharmacy` | Dispensación, devoluciones, medicamentos de control especial, MIPRES | 3 |
| `inventory` | Bodegas, lotes, vencimientos, movimientos y kárdex | 3 |
| `purchasing` | Proveedores, órdenes de compra, recepción | 3 |
| `billing` | Cargos por atención, tarifas por contrato, factura electrónica en salud con RIPS | 4 |
| `claims` | Radicación, devoluciones, glosas y respuestas | 4 |
| `receivables` | Cartera por pagador y edades, recaudos, conciliaciones | 4 |
| `accounting` | Contabilidad configurable: NIIF para privados o régimen de la CGN para ESE; presupuesto público y reportes SIHO | 4 |
| `legal` | Contratos con pagadores, consentimientos informados, PQRS, requerimientos y tutelas, seguimiento de habilitación | 5 |
| `staff` | Talento humano: vinculación, turnos, novedades | 5 |

## Datos

- **PostgreSQL 16, un esquema por módulo.** Las claves foráneas entre esquemas se permiten solo hacia tablas de identidad estables (paciente, profesional, atención). Las migraciones son archivos numerados y nunca se editan una vez aplicadas.
- **Una institución por instalación.** Una IPS o una ESE con sus sedes, no varias empresas en la misma base: los datos de salud de dos instituciones no comparten tablas. La decisión está en [ADR 0002](adr/0002-una-institucion-por-instalacion.md).
- **La historia clínica no se borra ni se sobrescribe.** Cada registro clínico es inmutable una vez firmado; una corrección crea una versión nueva que referencia a la anterior, con quién, cuándo y por qué, como exige la Ley 2015 de 2020 ([normativa.md](normativa.md)).
- **Dinero en `numeric`**, con los totales calculados por la base.
- **Terminologías como datos versionados:** CIE-10 (y CIE-11 cuando termine la transición), CUPS, CUM, códigos de habilitación, tablas de referencia de RIPS. Cada registro guarda la versión de la tabla con la que se codificó.

## Seguridad

Los datos de salud son datos sensibles. El detalle de amenazas y controles está en [threat-model.md](threat-model.md); lo esencial:

- **Roles y relación de cuidado.** Un rol da permiso sobre un tipo de dato; además, para ver la historia de un paciente hay que tener una atención activa con él. Fuera de eso existe el acceso de emergencia, con justificación obligatoria y revisión posterior ([roles.md](roles.md)).
- **Bitácora de accesos encadenada.** Cada lectura y cada cambio de la historia clínica queda en una bitácora de solo inserción, con un hash que encadena cada entrada con la anterior para detectar alteraciones.
- **Segundo factor obligatorio** (TOTP) para todo el personal, access tokens de 10 minutos y refresh tokens rotativos con detección de reutilización.
- **Cifrado en tránsito y en reposo**; secretos solo por variables de entorno.
- **Nada de datos clínicos en los logs** ni en las métricas: solo identificadores.

## Integraciones

| Destino | Estándar | Cómo |
| --- | --- | --- |
| IHCE del Ministerio de Salud | HL7 FHIR R4, `Bundle` de tipo documento con `Composition` (RDA) | Se genera al cerrar la atención y sale por el outbox; ver [ADR 0003](adr/0003-fhir-hacia-afuera.md) |
| Mecanismo Único de Validación | RIPS en JSON como soporte de la FEV | Fase 5 |
| DIAN | Factura electrónica UBL 2.1 con el anexo del sector salud, firmada por un proveedor tecnológico | Interfaz `Provider` como en Órbita; fase 5 |
| Laboratorio / LIS | HL7 v2 (ORM/ORU) sobre MLLP | Fase 3 |
| MIPRES | Servicios web del Ministerio | Fase 3 |

Dentro de Galeno el modelo es propio y relacional; FHIR es el formato de intercambio, no el de almacenamiento. Así las consultas operativas (censo de camas, cartera por edades) son SQL directo y el cambio de una guía de implementación toca solo el módulo `interop`.

## Contabilidad configurable

Una clínica privada lleva NIIF; una Empresa Social del Estado lleva el régimen de la Contaduría General de la Nación, presupuesto público y reporta al SIHO. Galeno separa el **hecho económico** (se prestó un servicio, se recibió una compra, se pagó una glosa) de su **contabilización**: cada régimen es un conjunto de reglas que convierte hechos en asientos con su propio plan de cuentas. La decisión está en [ADR 0004](adr/0004-contabilidad-configurable.md).

## Stack

| Capa | Tecnología |
| --- | --- |
| API | Go con `net/http` (rutas con método y patrón), `pgx`, OpenAPI 3.1 escrito primero |
| Base de datos | PostgreSQL 16 |
| Consola | React + TypeScript + Vite, TanStack Query, tipos generados desde el contrato |
| Pruebas | Integración contra PostgreSQL real, `testify`, Vitest, Playwright |
| CI | gitleaks, gofmt, vet, staticcheck, gosec, govulncheck, pruebas, build |
