# Roles y permisos

El acceso combina tres cosas:

1. **Rol:** qué tipo de información y qué acciones permite (por ejemplo, prescribir o validar un resultado).
2. **Relación de cuidado:** para leer la historia clínica de un paciente hay que tener una atención activa con él o estar asignado a su servicio o cama.
3. **Sede y servicio:** el personal trabaja en sedes y servicios concretos, y lo que ve se limita a ellos.

Cada lectura y cada cambio de la historia clínica queda en la bitácora de accesos ([threat-model.md](threat-model.md)).

## Roles

| Rol | Puede |
| --- | --- |
| Médico | Leer y escribir la historia de sus pacientes, diagnosticar, ordenar procedimientos y laboratorios, prescribir, firmar epicrisis |
| Enfermería profesional | Notas y kárdex de enfermería, administración de medicamentos, signos vitales, triage |
| Auxiliar de enfermería | Signos vitales, administración registrada, notas de su turno |
| Bacteriología | Recibir muestras, registrar y validar resultados de laboratorio |
| Química farmacéutica / regencia de farmacia | Dispensar, validar fórmulas, manejar medicamentos de control especial |
| Admisiones | Registrar pacientes, citas y admisiones; ve datos demográficos y de aseguramiento, no la historia clínica |
| Facturación | Cargos, facturas y RIPS; ve lo facturable de la atención, no las notas clínicas |
| Auditoría de cuentas médicas | Revisar soportes clínicos de una factura glosada, con acceso limitado a esa atención |
| Cartera | Pagadores, radicaciones, glosas, recaudos |
| Contabilidad | Asientos, cierres, estados financieros, reportes |
| Compras y almacén | Proveedores, órdenes de compra, recepción, inventario |
| Talento humano | Personal, vinculación, turnos |
| Jurídica | Contratos, consentimientos, PQRS, requerimientos y tutelas; acceso a la historia solo por caso asignado |
| Gerencia | Tableros e indicadores agregados, sin datos clínicos individuales |
| Auditoría interna / control interno | Leer la bitácora de accesos y los cambios de configuración |
| Administración del sistema | Usuarios, roles, sedes, servicios y parámetros; **no** ve historias clínicas |

Un usuario puede tener varios roles, siempre por sede. Los roles se asignan con fecha de inicio y fin para turnos y reemplazos.

## Acceso de emergencia

Si un profesional necesita la historia de un paciente sin tener una atención activa con él (por ejemplo, en una urgencia que llega por otro servicio), puede abrir el **acceso de emergencia**:

- Escribe una justificación obligatoria.
- El acceso dura un tiempo limitado.
- Queda marcado en la bitácora y entra a una cola de revisión de auditoría interna.

## Reglas

- Ningún rol administrativo ve notas clínicas por defecto.
- Nadie aprueba su propio acceso ni revisa su propio acceso de emergencia.
- Los permisos se revisan en el servidor en cada petición; la consola solo oculta lo que el usuario no puede hacer.
