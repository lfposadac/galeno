# Plan por fases

Cada fase se entrega en PRs pequeños, cada uno con sus pruebas y su documentación. Toda norma que aparezca en una fase se verifica en la fuente oficial antes de construir sobre ella y queda en [normativa.md](normativa.md) con su enlace y la fecha.

## Fase 1: núcleo, admisiones e historia clínica

- [x] Arquitectura, normativa, roles y modelo de amenazas
- [x] Plataforma: configuración, base de datos, migraciones, OpenAPI, errores
- [x] Autenticación con segundo factor obligatorio y sesiones rotativas
- [x] Roles por sede con vigencia, permisos y administración de usuarios y sedes
- [x] Relación de cuidado y acceso de emergencia revisado por auditoría interna
- [x] Bitácora de accesos encadenada
- [x] Pacientes: índice maestro con tipos de documento de SISPRO, historia de cambios y autorizaciones de datos
- [x] Aseguramiento del paciente: entidades responsables de pago y afiliación con vigencia y tipo de usuario del RIPS (la validación contra la factura llega en la fase 5)
- [x] Profesionales (ReTHUS) y sedes
- [x] Atenciones por ámbito con equipo tratante
- [x] Historia clínica: notas de consulta, evolución y enfermería; diagnósticos CIE-10; firma inmutable y correcciones
- [x] Resumen Digital de Atención en FHIR R4 y envío por outbox (pendiente: validar contra los perfiles de la IHCE y usar sus sistemas de codificación)
- [x] Consola web y de administración
- [x] Servicios, consultorios y agendas por profesional
- [x] Citas: asignación por canal, cumplimiento, cancelación, reprogramación, demanda insatisfecha e indicadores de oportunidad (Res. 1552 de 2013)
- [x] Admisión: número único de ingreso consecutivo por sede y año, manilla de identificación con código de barras y búsqueda por escáner
- [x] Foto del paciente: opcional, con autorización propia (dato sensible), re-codificada sin metadatos
- [x] Órdenes CUPS y fórmula médica firmadas e inmutables, con anulación motivada (API; falta cargar la lista tabular oficial de la Res. 2706 de 2025 y el listado CUM)
- [x] Órdenes y fórmula en la consola y fórmula imprimible
- [x] Modelos de historia por especialidad (medicina general, pediatría y ginecología): campos obligatorios, listas y fórmulas calculadas por el servidor, versionados (pendiente: crear versiones desde la consola)

## Fase 2: urgencias y hospitalización

- [x] Triage con las cinco categorías de la Res. 5596 de 2015, reclasificación, tiempos de la sede, sala de espera e informe de tiempos (pendiente: archivo TGE195URGE de la Res. 373 de 2026 y pantalla pública de tiempos)
- [x] Escalas de riesgo SOFA (Vincent et al., 1996) y APACHE II (Knaus et al., 1985) calculadas por el servidor desde los valores registrados, con la versión de la tabla en cada registro y correcciones que conservan la anterior (pendiente: tomar los valores de laboratorio y signos vitales ya registrados cuando lleguen esos módulos, y otras escalas)
- [x] Camas por unidad, tipo de cuidado y complejidad; estados (disponible, ocupada, en desinfección, en mantenimiento) y mapa visual (pendiente: mapear los tipos de cuidado a la capacidad instalada que se declara en el REPS)
- [x] Censo diario, asignación y traslados con histórico; el egreso al cerrar la atención libera la cama (pendiente: cobro de la estancia, que llega con facturación)
- [x] Órdenes médicas, administración de medicamentos (kárdex con dosis programadas, omisiones con motivo y correcciones) y notas de enfermería
- [x] Indicadores de camas por unidad: porcentaje ocupacional, giro de cama y estancia promedio, para gerencia y sin datos de pacientes
- [x] Epicrisis y egreso: epicrisis con los datos del anexo técnico 1 de la Res. 2284 de 2023 (sustituido por la Res. 1885 de 2024), precargada desde la nota de ingreso, con diagnósticos de ingreso y egreso, condición al egreso e incapacidad; una hospitalización no se cierra sin ella (pendiente: documento de identidad del profesional, que hoy se identifica con su registro ReTHUS)
- [x] Accidentes de tránsito y eventos catastróficos: datos del Formulario Único de Reclamación (Circular ADRES 3 de 2026) con sus listas versionadas, a quién se reclama (aseguradora SOAT o ADRES) y qué falta para radicar (pendiente: número de factura, FUR SERVICIOS y archivo de cargue, que llegan con facturación)

## Fase 3: cirugía

- [x] Salas, programación quirúrgica y equipo (cirujano, anestesiólogo, ayudantes, instrumentación, circulante), sin cruces de sala ni de cirujano o anestesiólogo; el equipo entra al equipo de la atención
- [x] Estados de la cirugía: programada, en sala, cumplida con su descripción quirúrgica (numeral 4 del anexo técnico 1 de la Res. 2284 de 2023), cancelada con motivo
- [x] Carro quirúrgico con plantillas de insumos por procedimiento
- [x] Hoja de gastos con descargue al kárdex, devoluciones y cargo a la atención (lo factura la cuenta del paciente en la fase 5)
- [x] Registro de anestesia (numeral 5 del mismo anexo), productividad por cirujano, ocupación de salas, inicio puntual y tasa de cancelación

## Fase 4: laboratorio, imágenes, farmacia e inventario

- [x] Catálogo de exámenes por área, con notificación obligatoria y consentimiento cuando aplique
- [x] Tipo de muestra, tubo y condiciones de toma; número de accesión y rechazo con motivo (pendiente: técnicas por examen)
- [x] Resultados con parámetros, valores de referencia y críticos por edad y sexo, versiones con motivo y validación; aviso de críticos
- [x] Plantillas de informe de cultivo (aislamientos con recuento y antibiograma S/I/R con CIM) y de patología (macroscopía, microscopía y diagnóstico); interfaz HL7 v2.5.1 con el LIS: la orden sale como ORM^O01 y el resultado entra como ORU^R01, preliminar y por validar (pendiente: conexión MLLP)
- [x] Imágenes diagnósticas: lista del tecnólogo con accesión, StudyInstanceUID y dosis, lista de lectura, informe firmado con versiones y enlace al visor DICOMweb del PACS (`VIEWER_URL`)
- [x] Bodegas, lotes, vencimientos, mínimos y máximos; kárdex con costo promedio ponderado
- [x] Dispensación por lote leído del empaque o el que vence antes, entregas parciales y pendientes a 48 horas, devoluciones, medicamentos de control especial con libro de control
- [x] Trazabilidad con CUM y registro INVIMA: rastreo de un lote hasta los pacientes que lo recibieron y consolidado trimestral para el reporte de precios al SISMED (falta el archivo MED101 y las ventas con factura electrónica)
- [x] MIPRES: un medicamento no financiado con la UPC no se formula sin el número de prescripción MIPRES (20 dígitos) y su justificación, que quedan en la fórmula (pendiente: consulta y direccionamiento por los servicios web del Ministerio)
- [x] Proveedores con NIT y dígito de verificación, órdenes de compra aprobadas por otra persona, recepción parcial o total en inventario, legalización con la factura del proveedor (que debe cuadrar) y cuentas por pagar con pagos y edades

## Fase 5: contratación, facturación y cartera

- [x] Contratos por pagador con vigencia, tope y alertas de vencimiento (la alerta de ejecución del tope se calcula cuando haya facturación)
- [x] Manuales tarifarios con vigencia y ajuste por contrato, y precios propios por servicio (los valores cargados son de muestra)
- [x] Modalidades de pago: por evento, capitación (población y valor por persona al mes), pago global prospectivo y paquetes
- [ ] Liquidación quirúrgica por grupos y por puntos
- [x] Cuenta por atención con cargos de servicios al precio del contrato (o manual pleno para particulares) e insumos quirúrgicos al costo, anulación con motivo, prefactura parcial y final (pendiente: cargue automático desde cada servicio, liquidación quirúrgica y facturas globales por pagador)
- [x] Cuotas moderadoras y copagos con topes por evento y por año según la tabla del año (pendiente: distribución de la cuenta entre pagadores SOAT, ADRES y EPS)
- [ ] Factura electrónica en salud con RIPS (Res. 948 de 2026) y validación en el mecanismo del Ministerio
- [ ] Radicación, devoluciones, glosas y respuestas
- [x] Cartera por pagador con radicación, recaudos que no pasan del saldo y edades desde la radicación (pendiente: extractos, acuerdos de pago y cartera de difícil recaudo)
- [ ] Deterioro de cartera bajo NIIF

## Fase 6: contabilidad, tesorería y nómina

- [ ] Contabilidad configurable: NIIF para IPS privada y régimen de contabilidad pública para ESE, con presupuesto público y reportes SIHO
- [ ] Varios periodos abiertos, causación automática desde facturación, inventario, nómina y activos
- [ ] Terceros, centros de costo, IVA, ICA y retenciones; información exógena
- [ ] Estados financieros comparativos, conciliación bancaria y cierres mensual y anual
- [ ] Activos fijos
- [ ] Tesorería: cajas generales y menores, bancos, recibos de caja, comprobantes de egreso, notas bancarias, dispersión de pagos y boletín diario
- [ ] Nómina: devengados y deducciones por fórmula, periodos semanal, quincenal y mensual
- [ ] Novedades: incapacidades, licencias, vacaciones, horas extra, préstamos y embargos
- [ ] Seguridad social con planilla de autoliquidación, y nómina electrónica ante la DIAN
- [ ] Portal de autogestión para empleados

## Fase 7: pacientes, área legal y gerencia

- [ ] Portal del paciente: autogestión de citas, recordatorios por correo y teleconsulta
- [ ] Consentimientos informados
- [ ] PQRS, requerimientos y tutelas
- [ ] Reportes de alto costo y gestión del riesgo
- [ ] Seguimiento de estándares de habilitación
- [ ] Talento humano y turnos
- [ ] Tableros de gerencia con indicadores agregados
