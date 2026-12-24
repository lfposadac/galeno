import { expect, type Page } from '@playwright/test'
import { totp } from './totp'

/** Primera entrada de una cuenta: contraseña, configuración del TOTP y código. */
export async function firstSignIn(page: Page, who: { email: string; password: string; name: string }) {
  await page.goto('/')
  await page.getByLabel('Correo').fill(who.email)
  await page.getByLabel('Contraseña').fill(who.password)
  await page.getByRole('button', { name: 'Continuar' }).click()
  const secret = (await page.locator('code.secret').textContent())!.trim()
  await page.getByLabel('Código de 6 dígitos').fill(totp(secret))
  await page.getByRole('button', { name: 'Entrar' }).click()
  await expect(page.getByRole('heading', { name: `Hola, ${who.name}` })).toBeVisible()
}

export async function signOut(page: Page) {
  await page.getByRole('button', { name: 'Salir' }).click()
  await expect(page.getByRole('heading', { name: 'Entrar' })).toBeVisible()
}

/** Con E2E_SHOTS=dir guarda una captura de la pantalla (para revisar el diseño). */
export async function shot(page: Page, name: string) {
  if (process.env.E2E_SHOTS) await page.screenshot({ path: `${process.env.E2E_SHOTS}/${name}.png`, fullPage: true })
}
