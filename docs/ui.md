# Diseño de la consola

La consola la usan médicos, enfermería, admisiones y auditoría durante turnos largos, muchas veces con prisa y en pantallas compartidas. El diseño sigue lo que hacen los sistemas clínicos más usados y el sistema de diseño del NHS, no las tendencias de un producto de consumo.

| Decisión | Por qué |
| --- | --- |
| **Banda del paciente fija** (nombre, documento, edad, sexo, estado de la atención) arriba de toda pantalla clínica | Que nunca haya duda de a quién pertenece lo que se lee o se escribe; es el patrón de seguridad de los EHR (banda del paciente de Oracle Health/PowerChart y del NHS) |
| **Navegación lateral agrupada por tarea** (Atención, Control, Administración) y la sede siempre visible arriba | Cada rol ve solo lo suyo y sabe en qué sede está actuando |
| **Foco amarillo grueso**, bordes de 2 px y tipografía de 16 px | Se opera con teclado y en monitores viejos; contraste AA o mejor |
| **Tablas densas** con encabezados en versalitas | En un turno se leen muchas filas: más filas visibles, menos desplazamiento |
| **Estado por color de borde** en las notas (firmada, borrador, reemplazada) y el motivo de la corrección resaltado | El estado se ve antes de leer el texto |
| **Botón principal verde** solo para la acción que avanza el trabajo (guardar, firmar, abrir) | Una sola acción destacada por pantalla |

Los colores están en variables al inicio de `web/src/styles.css`.
