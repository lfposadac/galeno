# Plan por fases

Cada fase se entrega en PRs pequeños, cada uno con sus pruebas y su documentación.

## Fase 1: núcleo y historia clínica

- [x] Arquitectura, normativa, roles y modelo de amenazas
- [x] Plataforma: configuración, base de datos, migraciones, OpenAPI, errores
- [x] Autenticación con segundo factor obligatorio y sesiones rotativas
- [x] Roles por sede con vigencia, permisos y administración de usuarios y sedes
- [x] Relación de cuidado y acceso de emergencia revisado por auditoría interna
- [x] Bitácora de accesos encadenada
- [x] Pacientes: índice maestro con tipos de documento de SISPRO, historia de cambios y autorizaciones de datos
- [x] Aseguramiento del paciente: entidades responsables de pago y afiliación con vigencia y tipo de usuario del RIPS (la validación contra la factura llega en la fase 4)
- [x] Profesionales (ReTHUS) y sedes
- [ ] Servicios habilitados y agendas
- [x] Atenciones por ámbito con equipo tratante
- [ ] Citas de consulta externa
- [x] Historia clínica: notas de consulta, evolución y enfermería; diagnósticos CIE-10; firma inmutable y correcciones
- [ ] Órdenes CUPS y fórmula médica (con la tabla CUPS de la Res. 2706 de 2025)
- [x] Resumen Digital de Atención en FHIR R4 y envío por outbox (pendiente: validar contra los perfiles de la IHCE y usar sus sistemas de codificación)
- [x] Consola web: entrada con segundo factor, sedes, pacientes, atenciones, historia clínica (borrador, firma y corrección), acceso de emergencia y su revisión
- [x] Consola de administración: personal, roles por sede con vigencia, sedes, bitácora con verificación de la cadena y envíos a terceros

## Fase 2: urgencias y hospitalización

- [ ] Triage y atención de urgencias, observación, remisión
- [ ] Camas, censo, traslados
- [ ] Órdenes médicas, evolución, kárdex y notas de enfermería
- [ ] Epicrisis y egreso

## Fase 3: laboratorio, farmacia e inventario

- [ ] Órdenes de laboratorio, muestras, resultados y validación; HL7 v2 con el LIS
- [ ] Dispensación, devoluciones, medicamentos de control especial
- [ ] MIPRES
- [ ] Bodegas, lotes, vencimientos y kárdex
- [ ] Proveedores, órdenes de compra y recepción

## Fase 4: facturación, cartera y contabilidad

- [ ] Contratos y tarifas por pagador
- [ ] Factura electrónica en salud con RIPS y validación
- [ ] Radicación, devoluciones, glosas y respuestas
- [ ] Cartera por pagador y edades
- [ ] Contabilidad NIIF y CGN, presupuesto público, reportes SIHO

## Fase 5: área legal y administrativa

- [ ] Consentimientos informados
- [ ] PQRS, requerimientos y tutelas
- [ ] Seguimiento de estándares de habilitación
- [ ] Talento humano y turnos
- [ ] Tableros de gerencia con indicadores agregados
