# Normativa colombiana

Normas que aplican a un HIS en Colombia, qué exigen y cómo responde Galeno. Revisadas el **24 de diciembre de 2026**: el sector cambia seguido, así que cada norma lleva su fuente oficial y se revisa antes de construir el módulo que la toca.

Esto no es asesoría jurídica. Es la lectura técnica de un desarrollador para diseñar el software.

## Historia clínica e interoperabilidad

| Norma | Qué exige | En Galeno |
| --- | --- | --- |
| [Ley 2015 de 2020](https://www.funcionpublica.gov.co/eva/gestornormativo/norma.php?i=105472) | Crea la historia clínica electrónica interoperable. El paciente es titular de su historia y solo él autoriza su uso por terceros, salvo excepciones legales. Prohíbe divulgar los datos. Las correcciones se registran haciendo referencia al error que subsanan. | Registros clínicos inmutables una vez firmados; una corrección es una versión nueva que apunta a la anterior. Autorizaciones del paciente como datos con fecha y alcance. |
| [Resolución 1995 de 1999](https://normograma.supersalud.gov.co/compilacion/docs/resolucion_minsalud_r1995_99.htm), modificada por la Resolución 839 de 2017 | Manejo de la historia clínica: documento privado, obligatorio y sometido a reserva; características (integralidad, secuencialidad, racionalidad, disponibilidad, oportunidad); contenidos mínimos; custodia y tiempos de retención. | Plantillas por tipo de atención con los contenidos mínimos; firma del profesional en cada registro; políticas de retención por fecha de última atención. |
| [Proyecto de resolución de historia clínica (julio de 2026)](https://minsalud.gov.co/Normativa/proyactadm/PR%20HISTORIA%20CLINICAAJUSTADO22072026_20260722151143.pdf) | Unificaría las reglas de historia clínica y derogaría las Resoluciones 1995 de 1999 y 839 de 2017. **Aún es proyecto.** | Se sigue la norma vigente; el modelo de registros versionados deja margen para los cambios. |
| [Resolución 866 de 2021](https://www.minsalud.gov.co/sites/rid/Lists/BibliotecaDigital/RIDE/DE/DIJ/resolucion-866-de-2021.pdf) | Conjunto de elementos de datos clínicos relevantes para la interoperabilidad. | El modelo de la historia clínica cubre esos elementos y el módulo `interop` los mapea a FHIR. |
| [Resolución 1888 de 2025](https://www.minsalud.gov.co/sites/rid/Lists/BibliotecaDigital/RIDE/DE/DIJ/resolucion-1888-de-2025.pdf) | Adopta el Resumen Digital de Atención en Salud (RDA) dentro de la IHCE, con implementación progresiva y un mecanismo centralizado del Ministerio. Modificada en 2026 en su ámbito y contenido. | Al cerrar una consulta, urgencia u hospitalización se genera el RDA como `Bundle` FHIR R4 de tipo documento y se envía por el outbox. **Pendiente**: validar el documento con el validador oficial contra los perfiles colombianos y reemplazar los sistemas locales `urn:galeno:*` (tipo de documento, CIE-10, ReTHUS, NIT) por los de la guía; hoy es FHIR R4 base, no un RDA conforme. Guía técnica: <https://vulcano.ihcecol.gov.co/guia/>. Recursos del Ministerio: <https://www.minsalud.gov.co/ihce/Paginas/Normatividad.aspx>. |

## Identificación de pacientes

| Fuente | Qué define | En Galeno |
| --- | --- | --- |
| [Documento técnico 1 del FEV-RIPS](https://www.minsalud.gov.co/sites/rid/Lists/BibliotecaDigital/RIDE/DE/OT/campos-datos-reglas-validacion-soporte-fev-salud.pdf) (versión del 26 de junio de 2026, Res. 948 de 2026) | Datos del usuario: tipo de documento de la tabla `TipoIdPISIS`; número de 4 a 20 caracteres; sexo de la tabla `Sexo` (M, F, I); país ISO 3166-1; municipio DANE de 5 caracteres, obligatorio si el país es 170 (Colombia); la fecha de nacimiento no puede ser futura y la edad condiciona el tipo de documento. | Tabla `reference.document_types` versionada con su fuente; validaciones en el servicio y `CHECK` en la base. La regla edad–tipo de documento queda para la facturación, donde la valida el RIPS. |
| [Circular Externa 24 de 2019](https://normograma.supersalud.gov.co/compilacion/docs/circular_minsaludps_0024_2019.htm) | Tipos de identificación para nacionales (CC, TI, RC) y extranjeros (CE, PA, CD, SC, PE), CN, AS, MS, DE y SI. | Sembrados en la tabla de referencia. |
| Resolución 769 de 2024 | Estructura del número para AS (adulto sin identificar) y MS (menor sin identificar), según el documento técnico 1. | Pendiente de validar la estructura en el módulo de facturación. |
| [Guía FHIR de la IHCE](https://build.fhir.org/ig/cens-chile/IG-ihce-co/ValueSet-IdentificadoresPersonaVS.html) | Identificadores de persona para el RDA, incluido PT (Permiso por protección temporal). | Los mismos códigos se usan al generar el RDA. |

## Datos personales

| Norma | Qué exige | En Galeno |
| --- | --- | --- |
| [Ley 1581 de 2012](https://www.funcionpublica.gov.co/eva/gestornormativo/norma.php?i=49981) | Los datos relativos a la salud y los datos biométricos son sensibles (art. 5). Su tratamiento está prohibido salvo las excepciones del art. 6, como la autorización explícita del titular. Principios de finalidad, acceso restringido, seguridad y confidencialidad. Según la Superintendencia de Industria y Comercio ([concepto sobre datos sensibles](https://sedeelectronica.sic.gov.co/sites/default/files/normatividad/082018/Rad180171259TratamientoDatosSensibles.pdf), revisado el 31 de diciembre de 2026), los biométricos piden autorización escrita y ninguna actividad puede condicionarse a que el titular los entregue. | Autorizaciones por finalidad (atención, interoperabilidad, contacto, investigación y foto) que no se borran: una revocación es una fila nueva; acceso por rol y relación de cuidado; bitácora de accesos; exportación de los datos del paciente; nada de datos clínicos en logs. La foto del paciente se trata como dato sensible: es opcional (nada exige tenerla), solo se guarda con la autorización `photo` vigente y revocarla la borra. Ver [threat-model.md](threat-model.md). |

## Facturación, glosas y cartera

| Norma | Qué exige | En Galeno |
| --- | --- | --- |
| [Resolución 1552 de 2013](https://normograma.supersalud.gov.co/compilacion/docs/resolucion_minsaludps_1552_2013.htm) (revisada el 28 de diciembre de 2026; sin modificaciones registradas en el normograma de la Supersalud) | Agendas abiertas para asignar citas. Art. 2: por cada cita se registra la identificación y el contacto del usuario, la fecha en que la pidió, la fecha que pidió que se le asignara, la fecha asignada y el código del prestador. Art. 3: cada mes, por tipo de cita y especialidad, el total asignado, la suma de días entre la asignación y la solicitud y entre la asignación y la fecha deseada, sus promedios, los días mínimo y máximo, y las horas contratadas o disponibles. Medicina y odontología general, a no más de tres días hábiles salvo que el paciente pida otro plazo. | Cada cita guarda `requested_at` y `desired_date`; una reprogramación que pide la institución conserva la solicitud original. El informe `/v1/reports/appointment-opportunity` calcula las cifras del art. 3 por servicio, con las horas de agenda abiertas, la asistencia, las cancelaciones y la demanda insatisfecha. La obligación de reportar es de la EPS; Galeno da los datos al prestador. |
| [Paquete instruccional «Asegurar la correcta identificación del paciente en los procesos asistenciales»](https://minsalud.gov.co/salud/Documents/CalidadAtenci%C3%B3nEnSalud/Observatorio/Ideintificacion%20Paciente.pdf), de la [Guía técnica de buenas prácticas para la seguridad del paciente](https://www.minsalud.gov.co/salud/CAS/Paginas/seguridad-del-paciente.aspx) del Ministerio (revisado el 31 de diciembre de 2026). Es una guía técnica, no una norma | Identificar al paciente en todos los procesos asistenciales, con la manilla como instrumento. | La manilla lleva dos identificadores (nombre y documento) más la fecha de nacimiento y el número de ingreso en Code 128, que se escanea para abrir la atención. El documento no va en el código. |
| [Resolución 948 de 2026](https://normograma.supersalud.gov.co/compilacion/docs/resolucion_minsaludps_0948_2026.htm) | Reglamenta el RIPS como soporte de la factura electrónica de venta en salud y deroga las Resoluciones 2275 de 2023, 558 y 1884 de 2024. Los documentos técnicos (campos y reglas de validación) los publica el Ministerio y pueden cambiar sin una nueva resolución. Validación central en el Mecanismo Único de Validación, que entrega el CUV. | El RIPS se arma desde los registros de la atención, no a mano. Las reglas de validación se versionan como datos para seguir los documentos técnicos. Fase 5. |
| Tabla `RIPSTipoUsuarioVersion2` de SISPRO ([consulta](https://web.sispro.gov.co/WebPublico/Consultas/ConsultarDetalleReferenciaBasica.aspx?Code=RIPSTipoUsuarioVersion2), actualizada el 21 de septiembre de 2024) y lineamientos del Ministerio para el RIPS como soporte de la FEV (revisados el 26 de diciembre de 2026) | Campo U03 `tipoUsuario`: condición del usuario frente al sistema según la cobertura al momento de la atención; valores 01 a 12 (contributivo cotizante, beneficiario y adicional, subsidiado, no afiliado, especial o excepción, privados de la libertad, ARL, SOAT, planes voluntarios, particular) y 13 para el servicio militar obligatorio. Debe ser coherente con la entidad responsable de pago de la factura. | Tabla `reference.user_types` versionada; cada afiliación guarda su tipo de usuario con vigencia. Particular (12) y no afiliado (05) van sin pagador; los demás lo exigen. La coherencia con la cobertura de la factura se valida en la fase 5. |
| [Resolución 948 de 2026](https://normograma.supersalud.gov.co/compilacion/docs/resolucion_minsaludps_0948_2026.htm), art. 2 | Entidades responsables de pago: EPS, entidades adaptadas, ARL, entidades territoriales y administradoras de regímenes, cuando actúan como pagadoras. | Tabla `coverage.payers` que registra facturación con el código de la entidad; no trae códigos reales precargados: se cargan desde la fuente oficial al instalar. |
| [Resolución 2284 de 2023](https://normograma.supersalud.gov.co/compilacion/docs/resolucion_minsaludps_2284_2023.htm) | Soportes de cobro de la factura en salud y Manual Único de Devoluciones, Glosas y Respuestas (Anexo Técnico 3). Implementación gradual por las Resoluciones 1885 y 1886 de 2024. | Glosas y devoluciones con los códigos del manual, plazos y respuestas trazables. Fase 5. |
| Resolución 2335 de 2023 y Decreto 441 de 2022 | Acuerdos de voluntades entre pagadores y prestadores: ejecución, seguimiento y ajuste. | Contratos con pagadores, tarifas y modalidades de pago en `legal` y `billing`. |
| Ley 1438 de 2011, arts. 56 y 57 | Plazos de pago a prestadores y trámite de glosas. | Alertas de plazos en `claims` y `receivables`. |
| Resolución 1962 de 2025 | Sistema Integral de Información Financiera y Asistencial (SIIFA), implementado por fases. | Exportaciones hacia SIIFA cuando sus especificaciones estén publicadas. |

## Medicamentos

| Norma | Qué exige | En Galeno |
| --- | --- | --- |
| [Resolución 1478 de 2006](https://fne.minsalud.gov.co/extranet/Paginas/normatividad/docs/Resolucion_1478_2006.pdf), modificada por la Resolución 315 de 2020 | Control, custodia, registro y reporte de medicamentos de control especial. Los listados se actualizaron con la Resolución 116 de 2026. | Bodega y kárdex separados para control especial, recetario oficial, doble verificación y reportes. Fase 3. |
| [Resolución 1816 de 2026](https://www.alcaldiabogota.gov.co/sisjur/normas/Norma1.jsp?i=194235) | Procedimientos de MIPRES para tecnologías no financiadas con la UPC; aplica desde el 7 de diciembre de 2026 y deroga las Resoluciones 740 de 2024 y 2622 ([comunicado del Ministerio](https://www.minsalud.gov.co/Comunicaciones/noticias/2026/Paginas/Ministerio-de-Salud-anuncia-que-las-nuevas-reglas-de-MIPRES-comenzaran-a-aplicarse-el-7-de-diciembre.aspx)). | La prescripción de una tecnología no financiada queda en la historia clínica con su número MIPRES y su justificación. Fase 3. |

## Prestación de servicios

| Norma | Qué exige | En Galeno |
| --- | --- | --- |
| Resolución 3100 de 2019 | Habilitación de servicios de salud. Sigue vigente: la Resolución 1732 de 2026, que iba a reemplazarla, fue revocada por la Resolución 2080 de 2026 porque nunca se publicó. | Servicios habilitados por sede como datos: una atención solo se admite en un servicio habilitado. Seguimiento de estándares en `legal`. |
| [Resolución 1644 de 2026](https://normograma.supersalud.gov.co/compilacion/docs/resolucion_minsaludps_1644_2026.htm) | Telesalud y telemedicina; deroga la Resolución 2654 de 2019. Cuatro categorías: telexperticia, teleconcepto, teleconsulta y telemonitoreo. | La modalidad y la categoría se registran en la atención. Galeno no hace videollamadas; integra la plataforma que la institución use. |

## Codificación

| Norma | Qué exige | En Galeno |
| --- | --- | --- |
| Resolución 2706 de 2025 | Clasificación Única de Procedimientos en Salud (CUPS) vigente desde el 1 de enero de 2026. | Tabla CUPS versionada; cada orden guarda la versión. |
| Resoluciones 1442 de 2024 y 1657 de 2025 | Adopción de la CIE-11 con una transición de 36 meses; mientras tanto se codifica con CIE-10. | Diagnósticos CIE-10 en `reference.icd10` con su versión, en el formato de 4 caracteres sin punto (`I10X`, `J069`). La migración solo siembra una muestra; **pendiente**: cargar la tabla CIE10 completa de SISPRO y confirmar allí el formato. |

## Contabilidad e información pública

| Norma | Qué exige | En Galeno |
| --- | --- | --- |
| Resolución 414 de 2014 de la CGN y sus modificaciones | Marco normativo contable de las empresas que no cotizan en bolsa ni captan ahorro del público, que incluye a las ESE. | Régimen contable CGN configurable frente a NIIF para privados ([ADR 0004](adr/0004-contabilidad-configurable.md)). Fase 6. |
| [Decreto 2193 de 2004](https://www.funcionpublica.gov.co/eva/gestornormativo/norma.php?i=14136), compilado en el Decreto 780 de 2016 | Las instituciones públicas prestadoras reportan información financiera, presupuestal, de producción, cuentas por pagar y por cobrar al SIHO, por trimestre, dentro de los 45 días siguientes al cierre. | Reportes SIHO generados desde los datos de producción y contables. Fase 6. |

## Cómo se mantiene al día

1. Antes de construir un módulo se revisan sus normas en las fuentes oficiales (MinSalud, normogramas de Supersalud y Función Pública).
2. Lo que cambia con frecuencia (documentos técnicos de RIPS, listados de medicamentos, tablas de códigos) se modela como datos versionados, no como código.
3. Cada cambio de norma que afecte a Galeno actualiza esta página con su fecha y su fuente.
