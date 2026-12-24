# ADR 0003: FHIR R4 hacia afuera, modelo propio adentro

- Estado: aceptada
- Fecha: 2026-12-24

## Contexto

El Ministerio de Salud exige el Resumen Digital de Atención (RDA) en HL7 FHIR R4 a través de la IHCE (Resolución 1888 de 2025). Una opción es guardar todo como recursos FHIR (un servidor FHIR como base). Otra es un modelo relacional propio que se traduce a FHIR al intercambiar.

## Decisión

Modelo relacional propio en PostgreSQL; el módulo `interop` traduce a FHIR R4 (y más adelante a HL7 v2 para laboratorio) en los bordes.

## Razones

- Las consultas operativas del hospital (censo de camas, pendientes de enfermería, cartera por edades, glosas por pagador) son SQL directo sobre tablas pensadas para eso.
- Las guías de implementación cambian: un cambio en el perfil del RDA toca un traductor, no el esquema de la historia clínica.
- Lo que no es clínico (facturación, contabilidad, inventario) no tiene un buen modelo FHIR y quedaría partido entre dos mundos.

## Consecuencias

- Hay que mantener el mapeo entre el modelo interno y los perfiles FHIR colombianos, con pruebas contra ejemplos de la guía oficial.
- Si más adelante se necesita una API FHIR de lectura para terceros, se expone desde `interop` sobre el mismo modelo.
