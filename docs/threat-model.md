# Modelo de amenazas

Galeno guarda datos de salud: la categoría más sensible de datos personales en Colombia ([Ley 1581 de 2012](normativa.md#datos-personales)). Este documento se actualiza cada vez que se agrega o cambia un control.

## Activos

| Activo | Por qué importa |
| --- | --- |
| Historia clínica | Datos sensibles; su divulgación daña al paciente y está prohibida por ley |
| Índice de pacientes | Identidad, contacto y aseguramiento |
| Órdenes y prescripciones | Una alteración puede causar daño clínico directo |
| Medicamentos de control especial | Riesgo de desvío |
| Facturas, RIPS y cartera | Fraude y pérdida de ingresos |
| Credenciales del personal y llaves de integración (IHCE, DIAN) | Abren todo lo anterior |
| Bitácora de accesos | Es la prueba de quién vio qué |

## Amenazas y controles (STRIDE)

| Amenaza | Ejemplo | Control |
| --- | --- | --- |
| **Suplantación** | Robo de la contraseña de un médico | Segundo factor TOTP obligatorio (RFC 6238, secreto cifrado con AES-256-GCM y atado al usuario, código de un solo uso); contraseñas con Argon2id; 5 intentos fallidos (contraseña o código) bloquean 15 minutos; límite de peticiones por IP; mismo error y mismo tiempo para un correo inexistente |
| **Suplantación** | Robo de un refresh token | Solo se guarda su hash; rota en cada uso; reutilizar uno ya rotado revoca toda la familia; access tokens Ed25519 de 10 minutos; desactivar al usuario corta el acceso en la siguiente petición |
| **Manipulación** | Cambiar una nota o una dosis ya firmada | Triggers en la base rechazan UPDATE y DELETE de notas firmadas y de sus diagnósticos; una corrección es una nota nueva que reemplaza a la anterior y explica por qué; solo el autor edita y firma su borrador; transacciones con bloqueo en inventario y dispensación |
| **Repudio** | "Yo no prescribí eso" | Cada registro guarda autor, fecha y sede; bitácora `audit.events` de solo inserción (triggers que rechazan UPDATE, DELETE y TRUNCATE) encadenada con SHA-256 y verificable con `audit.verify()`; el evento se escribe en la misma transacción que la operación |
| **Manipulación** | Un administrador de la base desactiva los triggers y edita la bitácora | La cadena de hashes delata el primer evento alterado o borrado; la verificación se programa y su resultado se revisa fuera de la base |
| **Divulgación** | Un empleado curioseando la historia de un famoso o de un vecino | Relación de cuidado además del rol (equipo tratante de una atención en la sede, hasta 72 horas después del cierre); acceso de emergencia de 2 horas con justificación en la bitácora y revisión obligatoria de auditoría interna (nunca por quien lo usó); ningún rol administrativo ve notas clínicas |
| **Divulgación** | Datos clínicos en logs, métricas o mensajes de error | Logs y métricas solo con identificadores; errores genéricos hacia el cliente |
| **Divulgación** | Enumerar pacientes con búsquedas amplias | Búsqueda por documento exacto o por el comienzo del nombre (mínimo 3 letras, máximo 20 resultados, comodines escapados); cada búsqueda y cada lectura de un paciente queda en la bitácora con la sede, sin el texto buscado |
| **Divulgación** | Exportaciones masivas | Exportación por paciente o por factura; las masivas requieren rol específico y quedan en la bitácora |
| **Denegación de servicio** | Caída del Ministerio o de la DIAN bloqueando la atención | Outbox con reintentos: el evento se encola en la transacción que cierra la atención y lo despacha un worker con backoff exponencial (hasta 6 h, 10 intentos); un rechazo del destinatario (4xx) no se reintenta y queda contado en `/v1/interop/outbox` |
| **Divulgación** | El RDA viajando sin cifrar o con datos de más | `RDA_ENDPOINT` solo `https://` en producción; token por variable de entorno; solo salen notas firmadas vigentes (ni borradores ni versiones reemplazadas); el error guardado de un envío lleva el estado HTTP, nunca la respuesta |
| **Divulgación** | Leer la manilla de un paciente fuera de la clínica para saber quién es | El código de barras lleva solo el número de ingreso, no el documento; buscar por ese número exige sesión, rol y relación de cuidado en la sede (`/v1/admissions/{number}` aplica las mismas reglas que leer la atención) y un número de otra sede no existe |
| **Manipulación** | Dos admisiones a la vez con el mismo número, o huecos que ocultan ingresos borrados | El consecutivo avanza en la transacción que crea la atención, bajo el bloqueo de la fila del contador: sin repetidos ni saltos; la base exige el formato y la unicidad del número |
| **Manipulación** | Subir como «foto» un SVG o HTML con script, o una imagen que agote la memoria al abrirla | Se revisa el contenido, no el `Content-Type`: solo JPEG o PNG reales; 5 MB como máximo por `MaxBytesReader`; las dimensiones se leen de la cabecera y se rechazan más de 8 000 px por lado o 40 millones de píxeles antes de decodificar; lo que se guarda es un JPEG nuevo que produce el servidor, y la base exige ese tipo y su tamaño |
| **Divulgación** | La foto lleva en EXIF la ubicación, la hora o el equipo, o queda en una caché compartida | El servidor vuelve a codificar la imagen (el JPEG nuevo no trae metadatos); se sirve con `Cache-Control: private, no-store` y solo con sesión, rol y sede; la consola la muestra desde un blob en memoria y no hay URL pública; cada lectura queda en la bitácora (`patients.photo_read`) |
| **Manipulación** | Cambiar la dosis o el procedimiento de una orden o una fórmula ya firmada, o borrar una para ocultarla | Se firman al crearse y triggers en la base rechazan UPDATE y DELETE de órdenes, fórmulas, sus líneas y sus anulaciones; anular deja el motivo, quién y cuándo, y solo lo hace quien firmó; cada orden y línea guarda la versión del catálogo que usó |
| **Manipulación** | Mandar un IMC o una presión media inventados, o cambiar un modelo de historia para que una nota vieja diga otra cosa | Las fórmulas las calcula el servidor e ignora lo que llegue en esos campos; cada valor se valida contra la versión del modelo (tipo, rango, lista, obligatorio); una versión publicada no cambia (trigger), solo se retira, y cada nota guarda el modelo y la versión con que se escribió |
| **Manipulación** | Cambiar lo que se dijo que se envió al Ministerio | Copia de cada RDA en `interop.documents`: un trigger rechaza cambios al cuerpo y borrados; los reintentos envían exactamente el mismo documento; armado y envío quedan en la bitácora (`interop.rda_built`, `interop.rda_sent`) |
| **Suplantación** | Robo de la sesión de la consola desde un equipo compartido | Tokens solo en memoria (nada en `localStorage`, `sessionStorage` ni cookies); cierre tras 15 minutos sin actividad; salir revoca la familia del refresh token en el servidor |
| **Manipulación** | XSS en la consola para leer historias | CSP estricta en `index.html` (solo el mismo origen, sin `unsafe-inline`, `frame-ancestors 'none'`); React escapa el texto; sin dependencias que inyecten scripts de terceros |
| **Denegación de servicio** | Fuerza bruta o abuso de la API | Bloqueo de la cuenta tras 5 intentos fallidos durante 15 minutos; 60 peticiones de entrada por IP cada 5 minutos (un hospital sale por una sola IP y en el cambio de turno entran decenas de personas, con tres peticiones cada una); 120 renovaciones por IP; tiempos máximos en el servidor HTTP |
| **Elevación de privilegios** | Un usuario de admisiones leyendo notas clínicas | Permisos revisados en el servidor en cada petición, por sede y con vigencia; pruebas que intentan accesos cruzados entre roles y sedes; cada denegación queda en la bitácora |
| **Elevación de privilegios** | Un administrador se asigna un rol clínico o se audita a sí mismo | Nadie cambia sus propios roles ni su cuenta (regla en el servicio y `CHECK` en la base); `system_admin` no tiene permisos clínicos ni de auditoría |
| **Elevación de privilegios** | IDOR: pedir la historia de otro paciente cambiando el ID | Toda lectura clínica verifica rol y relación de cuidado con ese paciente en la sede; las lecturas denegadas quedan en la bitácora (`records.read_denied`); el acceso de emergencia permite leer, no escribir |
| **Manipulación** | Cambiar la EPS de un paciente para facturar a otro pagador | Solo admisiones registra afiliaciones y solo facturación crea o desactiva pagadores; una afiliación nueva cierra la anterior sin borrarla, la base rechaza dos vigentes en la misma fecha (restricción de exclusión) y cada cambio y cada lectura quedan en la bitácora (`coverage.record`, `coverage.read`) |
| **Manipulación** | Dar una cita en un cupo ya tomado, o cruzar agendas para inflar la oferta | La base rechaza dos citas activas en el mismo cupo, dos citas cruzadas del mismo paciente y dos franjas del mismo profesional o consultorio a la vez (restricciones de exclusión); solo admisiones asigna y abre agendas, y toda franja, cita y consulta de agenda queda en la bitácora |
| **Divulgación** | La sala de espera de urgencias, a la vista en una pantalla, deja ver por qué consulta cada paciente | `/v1/emergency/queue` devuelve solo identificación, número de ingreso, categoría y tiempos: el motivo y los signos son historia clínica y se leen en la atención, con relación de cuidado y en la bitácora (`encounters.triage_read`) |
| **Manipulación** | Bajar la categoría de un paciente ya clasificado para que su espera no aparezca fuera de tiempo, o borrar la clasificación | Un trigger rechaza `UPDATE` y `DELETE` en `encounters.triage`; reclasificar crea una fila que apunta a la anterior (`supersedes` único) y queda en la bitácora (`encounters.retriage`); los tiempos se miden desde la última clasificación, y el informe muestra también la llegada a triage |
| **Elevación de privilegios** | Clasificar en triage para ganar acceso a la historia de un paciente | Solo roles con `emergency.triage` en esa sede, solo en atenciones de urgencias abiertas y antes de la consulta médica; quien clasifica entra al equipo con el rol `triage` y eso queda en la bitácora |
| **Manipulación** | Dos pacientes en la misma cama, o reescribir por dónde pasó un paciente para ocultar un traslado | Índices únicos parciales en la base: una estancia abierta por cama y por atención; un trigger rechaza borrar estancias o cambiar una cerrada; el egreso lo hace un trigger al cerrar la atención, en la misma transacción; cada asignación y traslado queda en la bitácora (`inpatient.bed_assign`, `inpatient.transfer`) |
| **Divulgación** | El mapa de camas muestra quién está hospitalizado | Solo con `patients.read` en la sede, sin datos clínicos (nombre, documento, número de ingreso, desde cuándo) y cada consulta queda en la bitácora (`inpatient.bed_map`); la historia de camas de una atención pide la misma relación que ver la atención |
| **Repudio y manipulación** | Cambiar lo que se registró de una dosis (marcar como dada una que no se dio) o registrarla sin estar a cargo | `records.administrations` es de solo inserción (trigger); una dosis tiene un solo registro vigente (índice único parcial) y cambiarla exige un motivo y crea una fila que apunta a la anterior; solo enfermería del equipo de cuidado, en atenciones abiertas de hospitalización o urgencias y sobre fórmulas vigentes; la hora no puede ser futura ni muy anterior a la programada; cada registro y corrección queda en la bitácora (`records.administration`, `records.administration_correct`) |
| **Manipulación** | Dar egreso sin dejar la epicrisis, o cambiar la condición al egreso o la incapacidad después de firmada | El cierre de la atención corre una revisión del módulo de historia dentro de la misma transacción: una hospitalización no se cierra sin epicrisis firmada ni ninguna atención con una epicrisis en borrador; la condición al egreso vive en `records.discharges`, protegida por el mismo trigger que las notas firmadas; una epicrisis por atención (índice único parcial) y las correcciones encadenan versiones con motivo |
| **Manipulación** | Registrar un puntaje de gravedad que no corresponde a los valores medidos, o cambiarlo después | El cliente envía solo los valores; el puntaje de cada componente y el total los calcula el servidor con la tabla publicada, cuya versión queda en el registro; `records.assessments` es de solo inserción y una corrección exige motivo y apunta a la anterior; solo médicos del equipo, en atenciones abiertas de urgencias u hospitalización, y cada registro queda en la bitácora |
| **Divulgación** | Los datos del accidente incluyen documento, dirección y teléfono del propietario y del conductor del vehículo, que no son pacientes | Solo admisiones (`admissions.manage`) de la sede los registra y los lee; cada lectura, cambio y consulta de la bandeja queda en la bitácora sin los datos; lo anterior a cada cambio queda en `accidents.event_history`; el módulo no los expone en la historia clínica ni en el RDA |

## Datos en la cadena de suministro

- Secretos solo por variables de entorno; gitleaks en CI.
- Dependencias con Dependabot, govulncheck y `npm audit`.
- Imágenes de contenedor mínimas, sin herramientas de depuración.

## Fuera de alcance de este repositorio

- La seguridad física y de red de la institución.
- La gestión de identidades corporativa (se puede integrar por OIDC).
- La certificación de habilitación y los acuerdos con el Ministerio, la DIAN o los pagadores.
