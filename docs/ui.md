# Diseño de la consola

La consola la usan médicos, enfermería, admisiones y auditoría durante turnos largos, muchas veces con prisa y en pantallas compartidas. El diseño sigue lo que hacen los sistemas clínicos más usados y el sistema de diseño del NHS, no las tendencias de un producto de consumo.

| Decisión | Por qué |
| --- | --- |
| **Banda del paciente fija** (nombre, documento, edad, sexo, estado de la atención) arriba de toda pantalla clínica | Que nunca haya duda de a quién pertenece lo que se lee o se escribe; es el patrón de seguridad de los EHR (banda del paciente de Oracle Health/PowerChart y del NHS) |
| **Navegación lateral agrupada por tarea** (Atención, Facturación, Control, Administración) y la sede siempre visible arriba | Cada rol ve solo lo suyo y sabe en qué sede está actuando |
| **Foco amarillo grueso**, bordes de 2 px y tipografía de 16 px | Se opera con teclado y en monitores viejos; contraste AA o mejor |
| **Tablas densas** con encabezados en versalitas | En un turno se leen muchas filas: más filas visibles, menos desplazamiento |
| **Estado por color de borde** en las notas (firmada, borrador, reemplazada) y el motivo de la corrección resaltado | El estado se ve antes de leer el texto |
| **Botón principal verde** solo para la acción que avanza el trabajo (guardar, firmar, abrir) | Una sola acción destacada por pantalla |

Los colores están en variables al inicio de `web/src/styles.css`.

## Demo pública

`VITE_DEMO=true BASE_PATH=/galeno/ npm run build` compila la consola con una API en el navegador (`web/src/demo`), publicada en <https://lfposadac.github.io/galeno/>. Responde las rutas de `openapi.yaml` con personal y pacientes ficticios y aplica las mismas reglas que el servidor:

- permisos por rol y sede (copia de `internal/modules/access/roles.go`);
- relación de cuidado (`encounters.HasCare`: equipo de una atención abierta o cerrada hace menos de 72 horas, o acceso de emergencia vigente);
- notas firmadas inmutables, correcciones que apuntan a la nota anterior y bitácora de cada lectura, incluidas las denegadas.

`web/src/demo/demo.test.ts` prueba esas reglas: segundo factor, lectura denegada sin relación de cuidado, acceso de emergencia, admisiones sin historia, enfermería sin notas médicas , firma con diagnóstico principal y traslado de EPS que cierra la afiliación anterior, y citas sin cupos dobles con reprogramación. Las cuentas de la demo (`web/src/auth/demo.ts`) solo existen en ese build; las rutas van después de `#`, porque GitHub Pages no reescribe rutas dentro de una carpeta.
