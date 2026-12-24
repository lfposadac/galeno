# Galeno

Sistema de información hospitalaria (HIS) para clínicas y hospitales de Colombia: pacientes, historia clínica electrónica, admisiones, consulta externa, urgencias, hospitalización, laboratorio, farmacia, facturación electrónica en salud con RIPS, glosas, cartera, contabilidad, proveedores, talento humano y el área legal.

> **Proyecto de portafolio.** Usa solo datos ficticios. No está habilitado ni certificado para atender pacientes reales; conectarlo a la historia clínica interoperable del Ministerio, a la DIAN o a un pagador real exige procesos que este repositorio no reemplaza.

**In English:** Galeno is a hospital information system for Colombia, built as a portfolio project with fictitious data: a modular Go monolith on PostgreSQL with a React console, HL7 FHIR R4 for the national Digital Care Summary (RDA), RIPS-backed health e-invoicing, claim denials, receivables and accounting for both private clinics (IFRS) and public hospitals (CGN).

## Estado

Fase 1 en curso: plataforma (usuarios, roles, auditoría de accesos), pacientes, profesionales, admisiones, consulta externa con historia clínica y envío del Resumen Digital de Atención. El plan completo por fases está en [docs/roadmap.md](docs/roadmap.md).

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
