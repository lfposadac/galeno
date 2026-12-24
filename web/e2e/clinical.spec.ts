import { expect, test } from '@playwright/test'
import { CLINICAL } from './env'
import { firstSignIn, shot, signOut } from './session'

test.setTimeout(90_000)

test('atención completa: admisiones abre, la médica escribe, firma, corrige y cierra; otro médico entra por emergencia y auditoría revisa', async ({ page }) => {
  // Admisiones registra al paciente y abre la atención con la médica tratante.
  await firstSignIn(page, CLINICAL.admissions)
  await page.getByRole('link', { name: 'Pacientes' }).click()
  await page.getByRole('link', { name: 'Registrar paciente' }).click()
  await page.getByLabel('Número de documento').fill('1000000077')
  await page.getByLabel('Primer nombre').fill('Tomás')
  await page.getByLabel('Primer apellido').fill('Ficticio')
  await page.getByLabel('Fecha de nacimiento').fill('1985-03-10')
  await page.getByLabel('Sexo').selectOption('M')
  await page.getByLabel('Municipio de residencia').fill('05001')
  await page.getByRole('button', { name: 'Registrar', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Tomás Ficticio' })).toBeVisible()

  const open = page.getByRole('form', { name: 'Abrir atención' })
  await open.getByLabel('Servicio').fill('Medicina general')
  await open.getByLabel('Profesional tratante').selectOption({ label: CLINICAL.doctor.name })
  await open.getByRole('button', { name: 'Abrir atención' }).click()
  await expect(page.getByText(`${CLINICAL.doctor.name} (Tratante)`).first()).toBeVisible()

  const team = page.getByRole('form', { name: 'Sumar al equipo' })
  await team.getByLabel('Persona').selectOption({ label: CLINICAL.nurse.name })
  await team.getByRole('button', { name: 'Sumar al equipo' }).click()
  await expect(page.getByText(`${CLINICAL.nurse.name} (Enfermería)`).first()).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Notas de esta atención' })).toHaveCount(0)
  await signOut(page)

  // La médica escribe la consulta con diagnóstico CIE-10 y la firma.
  await firstSignIn(page, CLINICAL.doctor)
  await page.getByRole('link', { name: 'Mis atenciones' }).click()
  await page.getByRole('link', { name: 'Tomás Ficticio' }).click()
  await page.getByRole('button', { name: 'Nueva nota' }).click()
  const editor = page.getByRole('form', { name: 'Nueva nota' })
  await editor.getByLabel('Motivo de consulta').fill('Dolor de cabeza de tres días')
  await editor.getByLabel('Examen físico').fill('Sin signos de alarma')
  await editor.getByLabel('Plan').fill('Analgesia y control en una semana')
  await editor.getByLabel('Buscar diagnóstico').fill('cefa')
  await editor.getByRole('button', { name: /R51X/ }).click()
  await shot(page, 'c1-editor')
  await editor.getByRole('button', { name: 'Guardar borrador' }).click()

  const note = page.getByRole('article').filter({ hasText: 'Dolor de cabeza de tres días' })
  await expect(note).toContainText('Borrador')
  await expect(note).toContainText('R51X')
  await note.getByRole('button', { name: 'Firmar' }).click()
  await expect(note).toContainText('Firmada')

  // Una nota firmada no se edita: se corrige con una versión nueva y un motivo.
  await note.getByRole('button', { name: 'Corregir' }).click()
  const amend = page.getByRole('form', { name: 'Corregir nota firmada' })
  await amend.getByLabel('Motivo de la corrección').fill('El tiempo de evolución era de una semana')
  await amend.getByLabel('Motivo de consulta').fill('Dolor de cabeza de una semana')
  await amend.getByRole('button', { name: 'Guardar borrador' }).click()
  const fixed = page.getByRole('article').filter({ hasText: 'Dolor de cabeza de una semana' })
  await fixed.getByRole('button', { name: 'Firmar' }).click()
  await expect(fixed).toContainText('Firmada')
  await expect(page.getByRole('article').filter({ hasText: 'tres días' })).toContainText('Reemplazada por una corrección')

  await shot(page, 'c2-notes')
  await page.getByRole('button', { name: 'Cerrar atención' }).click()
  await page.getByRole('button', { name: 'Sí, cerrar' }).click()
  await expect(page.getByText(/Cerrada/)).toBeVisible()
  await signOut(page)

  // Otro médico sin relación de cuidado: solo por acceso de emergencia.
  await firstSignIn(page, CLINICAL.other)
  await page.getByRole('link', { name: 'Pacientes' }).click()
  await page.getByRole('form', { name: 'Buscar por documento' }).getByLabel('Número').fill('1000000077')
  await page.getByRole('form', { name: 'Buscar por documento' }).getByRole('button', { name: 'Buscar' }).click()
  await page.getByRole('link', { name: 'Tomás Ficticio' }).click()
  await page.getByRole('link', { name: 'Historia clínica' }).click()
  const emergency = page.getByRole('form', { name: 'Acceso de emergencia' })
  await shot(page, 'c3-emergency')
  await emergency.getByLabel('Justificación').fill('Paciente llega inconsciente a urgencias y no hay tratante disponible')
  await emergency.getByRole('button', { name: 'Abrir acceso de emergencia' }).click()
  await expect(page.getByRole('article').filter({ hasText: 'Dolor de cabeza de una semana' })).toBeVisible()
  await signOut(page)

  // Auditoría interna revisa el acceso.
  await firstSignIn(page, CLINICAL.auditor)
  await page.getByRole('link', { name: 'Accesos de emergencia' }).click()
  await expect(page.getByText('Paciente llega inconsciente')).toBeVisible()
  await page.getByLabel('Nota de la revisión').fill('Urgencia real, verificada con el turno')
  await page.getByRole('button', { name: 'Justificado', exact: true }).click()
  await expect(page.getByText('No hay accesos pendientes.')).toBeVisible()

  // La bitácora muestra la lectura por emergencia y su cadena está íntegra.
  await page.getByRole('link', { name: 'Bitácora' }).click()
  await page.getByRole('button', { name: 'Verificar la cadena' }).click()
  await expect(page.getByRole('status')).toContainText('íntegra')
  await page.getByLabel('Acción').fill('records.read_emergency')
  await page.getByRole('button', { name: 'Filtrar' }).click()
  await expect(page.getByRole('cell', { name: 'records.read_emergency' }).first()).toBeVisible()
  await expect(page.getByRole('row', { name: /encounters\.closed/ })).toBeVisible()
  await shot(page, 'c4-audit')
})
