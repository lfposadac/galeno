# ADR 0002: Una institución por instalación

- Estado: aceptada
- Fecha: 2026-12-24

## Contexto

Galeno podría ser multiempresa como Órbita (varias instituciones en la misma base, separadas por un identificador). En salud eso tiene costos que en un ERP no son tan graves:

- Un error de filtro entre instituciones expone historias clínicas, el dato más sensible.
- Cada institución es responsable de la custodia de sus historias y tiene su propia habilitación, sus contratos con pagadores y su régimen contable (privada NIIF o ESE con la CGN).
- Las instituciones suelen exigir que sus datos estén en una base propia, con respaldos y retención propios.

## Decisión

Una instalación de Galeno atiende a **una institución** (una IPS o una ESE) con **varias sedes**. La sede sí es una dimensión de los datos y del acceso.

## Consecuencias

- No existe la clase de error "la clínica A ve pacientes de la clínica B".
- Respaldos, retención y cifrado por institución sin lógica adicional.
- Ofrecerlo como servicio a varias instituciones significa una base (o un clúster) por institución, automatizado en el despliegue.
