# Galeno

Sistema de información hospitalaria (HIS) para clínicas y hospitales de Colombia. Hoy tiene pacientes y su aseguramiento, profesionales, sedes, agendas y citas, atenciones, historia clínica con firma, correcciones y modelos por especialidad, órdenes CUPS y fórmula médica, triage de urgencias, camas con censo diario, kárdex de enfermería, escalas SOFA y APACHE II, epicrisis y egreso, accidentes de tránsito y eventos catastróficos para reclamar a la ADRES o al SOAT, y envía el Resumen Digital de Atención al Ministerio. Tiene también la programación quirúrgica con su equipo, la descripción quirúrgica, el registro de anestesia, los indicadores de salas, el carro quirúrgico y la hoja de gastos, el inventario por bodegas con lotes, vencimientos, mínimos y kárdex con costo promedio, la dispensación de fórmulas con pendientes y control especial, el laboratorio clínico con muestras, resultados, críticos y validación, e imágenes diagnósticas con informe y enlace al visor del PACS. Facturación con RIPS, cartera y contabilidad vienen en las fases siguientes.

> **Proyecto de portafolio.** Usa solo datos ficticios. No está habilitado ni certificado para atender pacientes reales; conectarlo a la historia clínica interoperable del Ministerio, a la DIAN o a un pagador real exige procesos que este repositorio no reemplaza.

**In English:** Galeno is a hospital information system for Colombia, built as a portfolio project with fictitious data: a modular Go monolith on PostgreSQL with a React console. Phase 1 covers patients and their insurance, clinicians, scheduling, encounters, a signed, append-only clinical record with specialty templates, CUPS orders and prescriptions, two-factor sign-in, care-relationship access checks and a hash-chained access log, plus the national Digital Care Summary in HL7 FHIR R4. Phase 2 is done: emergency triage (five categories, re-triage, waiting room and wait times), beds (bed map, transfers with history, daily census and occupancy indicators), a nursing medication chart (scheduled doses, omissions with a reason, corrections that keep the original), server-calculated SOFA and APACHE II scores, discharge summaries that gate inpatient discharge, and traffic-accident and catastrophic-event data for ADRES and SOAT claims. Phase 3 is done: surgical scheduling and teams, operative reports, anesthesia records, operating-room indicators, surgical carts by procedure and an expense sheet that draws down stock and charges the encounter. Phase 4 has started with warehouse inventory: lots, expiry dates, minimum and maximum levels, and a stock card with weighted average cost, and prescription dispensing (earliest-expiry lots, partial fills owed within 48 hours, returns, controlled medicines with a control book), and the clinical lab (specimens with accession numbers, results flagged against age- and sex-specific ranges, critical-value notification and validation), and diagnostic imaging (technologist worklist with accession, DICOM StudyInstanceUID and dose, signed reports with versions, and a link to the PACS DICOMweb viewer). Billing with RIPS, receivables and accounting are planned for later phases.

**Demo:** <https://lfposadac.github.io/galeno/>. Eliges a quién encarnar (médica, enfermero, admisiones, farmacia, laboratorio, imágenes, auditoría, facturación, gerencia o administración) y el código del segundo factor aparece en pantalla. Corre en tu navegador con datos ficticios y las mismas reglas de acceso del servidor. Por ejemplo, la médica no puede abrir la historia de una paciente de otra sede sin un acceso de emergencia, y auditoría ve el intento.

![Nota de consulta firmada y su corrección, con la franja del paciente arriba](docs/img/historia.png)

## Estado

Fase 1 hecha: segundo factor obligatorio, roles por sede, relación de cuidado, acceso de emergencia que revisa auditoría, bitácora encadenada, pacientes con su aseguramiento, profesionales, agendas y citas con el informe de oportunidad, atenciones con número de ingreso y manilla, historia clínica con modelos por especialidad, órdenes CUPS, fórmula médica y el Resumen Digital de Atención (falta validarlo contra los perfiles de la IHCE). Fase 2 hecha: triage de urgencias con sala de espera y tiempos por categoría, y camas con mapa, traslados, censo diario e indicadores de ocupación, giro de cama y estancia promedio; el kárdex, con cada dosis programada, su registro u omisión y sus correcciones; las escalas SOFA y APACHE II, que calcula el servidor; y la epicrisis, sin la cual no hay egreso de hospitalización. Con los datos del Formulario Único de Reclamación de la ADRES para accidentes de tránsito y eventos catastróficos queda completa la fase 2. Fase 3 hecha: salas y programación quirúrgica sin cruces, equipo, entrada a sala, descripción quirúrgica y registro de anestesia inmutables, indicadores de ocupación y productividad, y el carro quirúrgico por procedimiento con su hoja de gastos, que descarga del kárdex y deja el cargo en la atención. Fase 4 en curso: bodegas por sede, productos con CUM e INVIMA, entradas por lote con vencimiento, traslados, ajustes con motivo, alertas de mínimos y vencimientos, y kárdex con costo promedio ponderado que calcula la base; dispensación desde la farmacia por lote leído o el que vence antes, con entregas parciales cuyo pendiente vence a las 48 horas, devoluciones al mismo lote y medicamentos de control especial con recetario oficial, plazo de 15 días y libro de control; laboratorio con lista de trabajo por sede, toma y rechazo de muestras, consentimiento cuando el examen lo exige, resultados con rangos por sexo y edad, críticos que exigen aviso, validación y corrección por versiones; imágenes con lista del tecnólogo, dosis cuando hay radiación, lista de lectura, informe firmado por versiones y enlace al visor DICOMweb del PACS. El plan completo está en [docs/roadmap.md](docs/roadmap.md).

## Documentación

| Documento | Contenido |
| --- | --- |
| [docs/development.md](docs/development.md) | Cómo correrlo y probarlo, API y consola web |
| [docs/ui.md](docs/ui.md) | Diseño de la consola para uso clínico |
| [docs/architecture.md](docs/architecture.md) | Monolito modular, módulos, datos, integraciones y seguridad |
| [docs/normativa.md](docs/normativa.md) | Normas colombianas que aplican, qué exigen y cómo las cubre Galeno, con sus fuentes |
| [docs/mercado.md](docs/mercado.md) | Los HIS más usados en el mundo y en Colombia, y qué tomamos de ellos |
| [docs/roles.md](docs/roles.md) | Roles, permisos y acceso de emergencia |
| [docs/threat-model.md](docs/threat-model.md) | Amenazas y controles para datos de salud |
| [docs/roadmap.md](docs/roadmap.md) | Fases y módulos |
| [docs/adr/](docs/adr/) | Decisiones de arquitectura |

## Contacto

Luis Fernando Posada Cano · luisposadacano12@gmail.com · [LinkedIn](https://www.linkedin.com/in/luis-fernando-posada-cano-202657168)

Las vulnerabilidades se reportan según [SECURITY.md](SECURITY.md).
