// Cuentas de la demo pública. Solo existen en el build con VITE_DEMO=true,
// donde la API es la de src/demo; con la API real estas cuentas no existen.
export const DEMO = import.meta.env.VITE_DEMO === 'true'
export const DEMO_PASSWORD = 'demo-galeno-2026'
export const DEMO_CODE = '246810'

import { t } from '../i18n'

// Cada persona ve otra parte del sistema: la médica escribe y firma notas, el
// enfermero solo notas de enfermería, admisiones no ve la historia clínica,
// auditoría revisa accesos de emergencia, facturación registra los pagadores,
// gerencia ve cifras sin datos de pacientes, farmacia maneja el inventario,
// laboratorio procesa muestras, imágenes realiza estudios, compras maneja
// proveedores y cuentas por pagar y
// administración maneja cuentas.
export const PERSONAS = [
  { email: 'medica@clinica.example', name: 'Ana María Restrepo', label: () => t('Médica') },
  { email: 'enfermero@clinica.example', name: 'Carlos Mejía', label: () => t('Enfermero') },
  { email: 'admisiones@clinica.example', name: 'Laura Gómez', label: () => t('Admisiones') },
  { email: 'auditoria@clinica.example', name: 'Jorge Ruiz', label: () => t('Auditoría interna') },
  { email: 'facturacion@clinica.example', name: 'Sofía Vargas', label: () => t('Facturación') },
  { email: 'gerencia@clinica.example', name: 'Patricia Uribe', label: () => t('Gerencia') },
  { email: 'farmacia@clinica.example', name: 'Diana Ospina', label: () => t('Farmacia') },
  { email: 'laboratorio@clinica.example', name: 'Natalia Cárdenas', label: () => t('Laboratorio') },
  { email: 'imagenes@clinica.example', name: 'Andrés Mora', label: () => t('Imágenes') },
  { email: 'compras@clinica.example', name: 'Mónica Rojas', label: () => t('Compras') },
  { email: 'cartera@clinica.example', name: 'Lucía Herrera', label: () => t('Cartera') },
  { email: 'admin@clinica.example', name: 'Administración del sistema', label: () => t('Administración') },
]
