# Los HIS del mercado y qué tomamos de ellos

Revisión hecha en diciembre de 2026 para decidir la arquitectura y el alcance de Galeno.

## Internacionales

| Sistema | Qué es | Qué tomamos |
| --- | --- | --- |
| **Epic** | El HIS dominante en hospitales de EE. UU.; primero en la suite general de *Best in KLAS 2026* por decimosexto año. Una sola base de datos integrada (Chronicles) para todo el hospital. | La base integrada: historia clínica, órdenes, farmacia y facturación sobre el mismo registro del paciente y la misma atención. Es el argumento central de [ADR 0001](adr/0001-monolito-modular.md). |
| **Oracle Health** (antes Cerner) | Segundo actor histórico, perdiendo participación. Modelo más distribuido. | Lo que evitar: migraciones largas y módulos que no comparten el mismo modelo del paciente. |
| **InterSystems TrakCare** | HIS integrado muy usado fuera de EE. UU., sobre la base de datos de InterSystems, con fuerte capacidad de interoperabilidad. | El motor de integración como pieza propia: en Galeno, el módulo `interop` y el outbox. |
| **Dedalus** | Grupo europeo con varias suites hospitalarias. | Configuración por país: lo normativo como datos y reglas versionadas. |
| **MV SOUL** (Brasil) | El HIS mejor evaluado de Latinoamérica en KLAS. | Que un HIS latinoamericano necesita la facturación a pagadores y la contabilidad dentro del mismo sistema, no al lado. |

## En Colombia

| Sistema | Qué es |
| --- | --- |
| **Hosvital** (Digital Ware) | HIS + ERP muy extendido en IPS y ESE. |
| **Gomedisys** | HIS en la nube (Azure), con HL7/CDA. |
| **SIIS** (Soltec) | HIS integrado con el ERP de Softland. |
| **Servinte** | HIS clínico usado en clínicas de alta complejidad. |
| **Dinámica Gerencial** | Sistema administrativo y asistencial frecuente en hospitales públicos. |

El patrón común: un solo proveedor cubre lo asistencial y lo administrativo (facturación, cartera, contabilidad pública o privada), porque en Colombia la factura, el RIPS y las glosas dependen de lo que se registró en la atención. Galeno sigue ese patrón.

## Código abierto

| Sistema | Qué tomamos |
| --- | --- |
| **OpenMRS** | Modelo de conceptos clínicos extensible y una comunidad grande en salud pública. |
| **Bahmni** | Mostrar cómo se integra un HIS con laboratorio (OpenELIS), ERP (Odoo) e imágenes (dcm4chee) por estándares. En Galeno el laboratorio y la contabilidad van dentro, pero las fronteras de integración se diseñan igual. |

## Conclusiones para Galeno

1. **Una base integrada**, como Epic, dividida en módulos con fronteras claras.
2. **Lo asistencial y lo administrativo en el mismo sistema**, como los HIS colombianos, porque la facturación en salud sale de la historia clínica.
3. **Estándares hacia afuera** (FHIR R4, HL7 v2, RIPS, UBL), con un modelo interno propio.
4. **Lo normativo como datos versionados**, para seguir los cambios frecuentes del Ministerio sin reescribir código.
