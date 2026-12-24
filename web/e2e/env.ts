// Cuentas ficticias que crea scripts/e2e-api.sh y e2e/global-setup.ts.
export const API = process.env.E2E_API ?? 'http://localhost:8080'
export const ADMIN = { email: 'admin@clinica.example', password: 'frase larga de prueba 2026' }
export const ADMISSIONS = { email: 'admisiones@clinica.example', password: 'otra frase larga de prueba', name: 'Admisiones Ficticia' }

// Cuentas del flujo clínico: cada una entra una sola vez (el TOTP no se reutiliza).
export const CLINICAL = {
  admissions: { email: 'admisiones2@clinica.example', password: 'frase larga de admisiones', name: 'Admisiones Dos', role: 'admissions' },
  doctor: { email: 'medica@clinica.example', password: 'frase larga de la medica', name: 'Médica Ficticia', role: 'doctor' },
  nurse: { email: 'enfermero@clinica.example', password: 'frase larga del enfermero', name: 'Enfermero Ficticio', role: 'nurse' },
  other: { email: 'otro.medico@clinica.example', password: 'frase larga del otro medico', name: 'Otro Médico', role: 'doctor' },
  auditor: { email: 'auditoria@clinica.example', password: 'frase larga de auditoria', name: 'Auditoría Interna', role: 'internal_audit' },
  sysadmin: { email: 'sistemas@clinica.example', password: 'frase larga de sistemas', name: 'Sistemas Ficticio', role: 'system_admin' },
} as const
