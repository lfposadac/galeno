// Cuentas ficticias que crea scripts/e2e-api.sh y e2e/global-setup.ts.
export const API = process.env.E2E_API ?? 'http://localhost:8080'
export const ADMIN = { email: 'admin@clinica.example', password: 'frase larga de prueba 2026' }
export const ADMISSIONS = { email: 'admisiones@clinica.example', password: 'otra frase larga de prueba', name: 'Admisiones Ficticia' }
