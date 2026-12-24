# ADR 0001: Monolito modular en Go sobre una sola base PostgreSQL

- Estado: aceptada
- Fecha: 2026-12-24

## Contexto

Un HIS cubre lo asistencial (historia clínica, órdenes, enfermería, laboratorio, farmacia) y lo administrativo (facturación, glosas, cartera, contabilidad). En Colombia lo segundo sale de lo primero: la factura en salud y su RIPS se arman con lo que se registró en la atención, y una glosa se responde con los soportes clínicos.

Los HIS más usados funcionan sobre una base de datos integrada ([mercado.md](../mercado.md)). Repartir el registro del paciente entre servicios con bases separadas obliga a sincronizar datos clínicos de forma eventual, y en un hospital eso significa órdenes o cargos que llegan tarde o no llegan.

El equipo es pequeño y la operación debe ser barata.

## Decisión

- Un solo binario Go con módulos en `internal/modules/<nombre>/`.
- Una base PostgreSQL con un esquema por módulo.
- Los módulos se comunican por interfaces Go, nunca leyendo tablas ajenas; una prueba de arquitectura lo verifica.
- Lo que sale del hospital usa un outbox transaccional y workers dentro del mismo binario.

## Consecuencias

- Las operaciones que cruzan módulos (admitir, ordenar, dispensar, cargar) son una transacción.
- Un solo despliegue y una sola base que respaldar.
- Si un módulo necesita escalar o tener equipo propio, su frontera ya existe para separarlo.
- La disciplina de fronteras depende de la prueba de arquitectura y de la revisión: sin ellas, un monolito modular se vuelve un monolito acoplado.
