import { expect, test } from '@playwright/test'
import { CLINICAL } from './env'
import { firstSignIn, shot } from './session'

test('sistemas crea una cuenta, le asigna y revoca un rol, la desactiva y crea una sede', async ({ page }) => {
  await firstSignIn(page, CLINICAL.sysadmin)
  await expect(page.getByRole('link', { name: 'Pacientes' })).toHaveCount(0)

  await page.getByRole('link', { name: 'Personal' }).click()
  await page.getByRole('button', { name: 'Crear cuenta' }).click()
  const form = page.getByRole('form', { name: 'Crear cuenta' })
  await form.getByLabel('Nombre completo').fill('Bacterióloga Ficticia')
  await form.getByLabel('Correo').fill('bacteriologa@clinica.example')
  await form.getByLabel('Contraseña inicial').fill('frase inicial de la bacterióloga')
  await form.getByRole('button', { name: 'Crear cuenta' }).click()
  await page.getByRole('link', { name: 'Bacterióloga Ficticia' }).click()
  await expect(page.getByText('Sin roles: la cuenta no puede hacer nada todavía.')).toBeVisible()

  const grant = page.getByRole('form', { name: 'Asignar rol' })
  await grant.getByLabel('Rol').selectOption('lab_scientist')
  await expect(grant).toContainText('lab.results')
  await grant.getByLabel('Sede').selectOption({ label: 'Sede principal' })
  await grant.getByRole('button', { name: 'Asignar rol' }).click()
  const row = page.getByRole('row', { name: /Bacteriólogo/ })
  await expect(row).toContainText('Vigente')
  await shot(page, 'a1-user')
  await row.getByRole('button', { name: 'Revocar' }).click()
  await expect(page.getByRole('row', { name: /Bacteriólogo/ })).toHaveCount(0)

  await page.getByRole('button', { name: 'Desactivar cuenta' }).click()
  await expect(page.getByRole('button', { name: 'Activar cuenta' })).toBeVisible()
  await expect(page.locator('.facts')).toContainText('Inactiva')

  await page.getByRole('link', { name: 'Sedes' }).click()
  const site = page.getByRole('form', { name: 'Crear sede' })
  await site.getByLabel('Código').fill('sede-norte')
  await site.getByLabel('Nombre').fill('Sede norte')
  await site.getByLabel('Municipio').fill('05088')
  await site.getByRole('button', { name: 'Crear sede' }).click()
  await expect(page.getByRole('cell', { name: 'SEDE-NORTE' })).toBeVisible()
})
