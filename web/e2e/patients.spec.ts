import { expect, test } from '@playwright/test'
import { ADMISSIONS } from './env'
import { totp } from './totp'

// E2E_SHOTS=dir guarda capturas de cada pantalla (para revisar el diseño).
const shot = async (page: import('@playwright/test').Page, name: string) => {
  if (process.env.E2E_SHOTS) await page.screenshot({ path: `${process.env.E2E_SHOTS}/${name}.png`, fullPage: true })
}

test('admisiones entra con segundo factor, registra y encuentra a un paciente', async ({ page }) => {
  await page.goto('/')
  await page.getByLabel('Correo').fill(ADMISSIONS.email)
  await page.getByLabel('Contraseña').fill(ADMISSIONS.password)
  await page.getByRole('button', { name: 'Continuar' }).click()

  // Primera entrada: se configura la app de autenticación.
  await expect(page.getByAltText('Código QR para la app de autenticación')).toBeVisible()
  await shot(page, '1-mfa')
  const secret = (await page.locator('code.secret').textContent())!.trim()
  await page.getByLabel('Código de 6 dígitos').fill(totp(secret))
  await page.getByRole('button', { name: 'Entrar' }).click()
  await expect(page.getByRole('heading', { name: `Hola, ${ADMISSIONS.name}` })).toBeVisible()

  await page.getByRole('link', { name: 'Pacientes' }).click()
  await page.getByRole('link', { name: 'Registrar paciente' }).click()
  await page.getByLabel('Número de documento').fill('1000000099')
  await page.getByLabel('Primer nombre').fill('Lucía')
  await page.getByLabel('Primer apellido').fill('Ficticia')
  await page.getByLabel('Fecha de nacimiento').fill('1990-05-01')
  await page.getByLabel('Municipio de residencia').fill('05001')
  await shot(page, '2-register')
  await page.getByRole('button', { name: 'Registrar', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Lucía Ficticia' })).toBeVisible()

  // Autorización de tratamiento de datos (Ley 1581 de 2012).
  const care = page.getByRole('row', { name: /Atención en salud/ })
  await care.getByRole('button', { name: 'Autorizar' }).click()
  await expect(care).toContainText('Autorizada')
  await shot(page, '3-patient')

  // Búsqueda por documento y por nombre, sin importar tildes.
  await page.getByRole('link', { name: 'Pacientes' }).click()
  await page.getByRole('form', { name: 'Buscar por nombre' }).getByLabel('Nombre').fill('lucia fic')
  await page.getByRole('form', { name: 'Buscar por nombre' }).getByRole('button', { name: 'Buscar' }).click()
  await expect(page.getByRole('link', { name: 'Lucía Ficticia' })).toBeVisible()

  await page.getByRole('form', { name: 'Buscar por documento' }).getByLabel('Número').fill('1000000099')
  await page.getByRole('form', { name: 'Buscar por documento' }).getByRole('button', { name: 'Buscar' }).click()
  await expect(page.getByRole('cell', { name: 'CC 1000000099' })).toBeVisible()
  await shot(page, '4-search')

  // Interfaz en inglés.
  await page.getByRole('button', { name: 'Switch to English' }).click()
  await expect(page.getByRole('heading', { name: 'Patients' })).toBeVisible()

  await page.getByRole('button', { name: 'Sign out' }).click()
  await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible()
})

test('la contraseña equivocada no revela si la cuenta existe', async ({ page }) => {
  await page.goto('/')
  await page.getByLabel('Correo').fill('nadie@clinica.example')
  await page.getByLabel('Contraseña').fill('no es la contraseña')
  await page.getByRole('button', { name: 'Continuar' }).click()
  await expect(page.getByRole('alert')).toBeVisible()
  await expect(page.getByLabel('Código de 6 dígitos')).toHaveCount(0)
})
