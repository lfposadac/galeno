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
| Auxiliar de farmacia | Dispensar fórmulas, sin medicamentos de control especial |
| Tecnólogo de imágenes | Realizar los estudios ordenados y registrarlos con su identificador del PACS, sin leer la historia |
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

## Permisos en el código

Los módulos piden **permisos**, no roles. La tabla rol → permisos vive en `internal/modules/access/roles.go`; las pruebas verifican que coincida con la base de datos y que ningún rol administrativo tenga permisos clínicos.

| Rol (código) | Permisos |
| --- | --- |
| `doctor` | `patients.read`, `clinical.read`, `clinical.write`, `clinical.order`, `clinical.prescribe`, `emergency.triage` |
| `nurse` | `patients.read`, `clinical.read`, `nursing.write`, `emergency.triage` |
| `nursing_assistant` | `patients.read`, `nursing.write` |
| `lab_scientist` | `patients.read`, `lab.results` |
| `pharmacist` | `patients.read`, `pharmacy.dispense`, `pharmacy.controlled`, `inventory.manage` |
| `pharmacy_technician` | `patients.read`, `pharmacy.dispense` (sin control especial) |
| `imaging_technologist` | `patients.read`, `imaging.perform` |
| `admissions` | `patients.read`, `patients.register`, `admissions.manage` |
| `billing` | `patients.read`, `billing.manage` |
| `claims_auditor` | `claims.review` |
| `receivables` | `receivables.manage`, `claims.review` |
| `accounting` | `accounting.manage` |
| `purchasing` | `purchasing.manage`, `inventory.manage` |
| `human_resources` | `staff.manage` |
| `legal` | `legal.manage` |
| `management` | `reports.aggregate` |
| `internal_audit` | `audit.read` |
| `system_admin` | `users.manage`, `sites.manage` |

Los permisos de atención y operación (clínicos, enfermería, laboratorio, farmacia, admisiones, facturación, compras) se evalúan **en la sede** que la consola envía en la cabecera `X-Site-ID`. Los de toda la institución (cartera, contabilidad, auditoría, usuarios, sedes) se evalúan en cualquier sede donde la persona tenga el rol.

Quien administra el sistema no lee la bitácora, y quien audita no administra usuarios: así nadie revisa su propio trabajo.

## Relación de cuidado

Tener `clinical.read` no basta para leer una historia. Además hay que estar en el **equipo tratante** de una atención del paciente en esa sede: abierta, o cerrada hace menos de 72 horas (resultados pendientes, epicrisis, seguimiento). Admisiones abre la atención con su profesional tratante, que debe tener un rol clínico vigente en la sede, y suma al resto del equipo; `GET /v1/clinicians` le muestra quiénes pueden atender en su sede. Admisiones ve la atención (quién la tiene a cargo y para qué paciente), nunca sus notas. Solo el tratante cierra la atención.

## Acceso de emergencia

Si un profesional necesita la historia de un paciente sin estar en su equipo (por ejemplo, en una urgencia que llega por otro servicio), puede abrir el **acceso de emergencia**:

- Escribe una justificación obligatoria de 20 a 500 caracteres.
- El acceso dura 2 horas y solo en su sede.
- La justificación queda en la bitácora encadenada y el acceso entra a una cola de revisión de auditoría interna, que concluye si estuvo justificado. Nadie revisa su propio acceso.

## Reglas

- Ningún rol administrativo ve notas clínicas por defecto.
- Nadie se asigna ni se quita roles, ni activa o desactiva su propia cuenta (la base también lo impide).
- Un rol no se borra: se revoca, y queda quién lo asignó, quién lo revocó y cuándo.
- Cada intento sin permiso queda en la bitácora como `access.denied`.
- Nadie aprueba su propio acceso ni revisa su propio acceso de emergencia.
- Los permisos se revisan en el servidor en cada petición; la consola solo oculta lo que el usuario no puede hacer.
