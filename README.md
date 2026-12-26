# Galeno

Sistema de información hospitalaria (HIS) para clínicas y hospitales de Colombia. Hoy tiene pacientes, profesionales, sedes, atenciones e historia clínica con firma y correcciones, y envía el Resumen Digital de Atención al Ministerio. Urgencias, hospitalización, laboratorio, farmacia, facturación con RIPS, cartera y contabilidad vienen en las fases siguientes.

> **Proyecto de portafolio.** Usa solo datos ficticios. No está habilitado ni certificado para atender pacientes reales; conectarlo a la historia clínica interoperable del Ministerio, a la DIAN o a un pagador real exige procesos que este repositorio no reemplaza.

**In English:** Galeno is a hospital information system for Colombia, built as a portfolio project with fictitious data: a modular Go monolith on PostgreSQL with a React console. Phase 1 covers patients, clinicians, encounters and a signed, append-only clinical record with two-factor sign-in, care-relationship access checks and a hash-chained access log, plus the national Digital Care Summary in HL7 FHIR R4. Billing with RIPS, receivables and accounting are planned for later phases.

**Demo:** <https://lfposadac.github.io/galeno/>. Eliges a quién encarnar (médica, enfermero, admisiones, auditoría o administración) y el código del segundo factor aparece en pantalla. Corre en tu navegador con datos ficticios y las mismas reglas de acceso del servidor. Por ejemplo, la médica no puede abrir la historia de una paciente de otra sede sin un acceso de emergencia, y auditoría ve el intento.

![Nota de consulta firmada y su corrección, con la franja del paciente arriba](docs/img/historia.png)

## Estado

Fase 1, casi completa. Hecho: segundo factor obligatorio, roles por sede, relación de cuidado, acceso de emergencia que revisa auditoría, bitácora encadenada, pacientes, profesionales, atenciones, historia clínica y el Resumen Digital de Atención (falta validarlo contra los perfiles de la IHCE). Falta: aseguramiento del paciente, servicios habilitados con agendas y citas, y órdenes CUPS con fórmula médica. Después vienen urgencias y hospitalización; el plan completo está en [docs/roadmap.md](docs/roadmap.md).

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
