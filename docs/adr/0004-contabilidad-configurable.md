# ADR 0004: Contabilidad configurable por régimen

- Estado: aceptada
- Fecha: 2026-12-24

## Contexto

Una clínica privada lleva contabilidad NIIF. Una Empresa Social del Estado aplica el marco de la Contaduría General de la Nación (Resolución 414 de 2014 y sus modificaciones), maneja presupuesto público y reporta al SIHO. Las dos facturan a pagadores con RIPS y responden glosas igual.

## Decisión

Separar el **hecho económico** de su **contabilización**:

- Los módulos operativos (facturación, glosas, cartera, compras, farmacia) registran hechos: "se facturó", "se aceptó una glosa", "se recibió una compra".
- Cada régimen (NIIF, CGN) es un conjunto de reglas versionadas que convierte hechos en asientos con su propio plan de cuentas. El régimen de la ESE agrega la ejecución presupuestal.
- La institución elige su régimen al instalar; el cambio de reglas en una vigencia no reescribe asientos anteriores.

## Consecuencias

- Los módulos operativos no conocen el plan de cuentas.
- Agregar un régimen o un cambio normativo es agregar o versionar reglas, con pruebas por tabla de casos.
- La contabilidad se puede regenerar desde los hechos para auditoría.
