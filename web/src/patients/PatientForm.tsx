import { useState, type FormEvent } from 'react'
import type { Schemas } from '../api/client'
import { t } from '../i18n'
import { ErrorBox, Field } from '../ui/ui'
import { useDocumentTypes } from './api'

type Input = Schemas['PatientInput']

const blank: Input = {
  document_type: 'CC', document_number: '', first_name: '', middle_name: null, first_surname: '', second_surname: null,
  birth_date: '', sex: 'F', country_code: '170', municipality_code: null, address: null, phone: null, email: null,
}

type Optional = 'middle_name' | 'second_surname' | 'municipality_code' | 'address' | 'phone' | 'email'

export function PatientForm(props: { initial?: Input; submitLabel: string; pending: boolean; error: unknown; onSubmit: (v: Input) => void }) {
  const types = useDocumentTypes()
  const [v, setV] = useState<Input>(props.initial ?? blank)
  const set = <K extends keyof Input>(k: K, value: Input[K]) => setV((prev) => ({ ...prev, [k]: value }))
  const opt = (k: Optional) => ({
    value: v[k] ?? '',
    onChange: (e: { target: { value: string } }) => set(k, e.target.value.trim() === '' ? null : e.target.value),
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    props.onSubmit({ ...v, document_number: v.document_number.trim().toUpperCase() })
  }
  const today = new Date().toISOString().slice(0, 10)

  return (
    <form className="form patient-form" onSubmit={submit}>
      <fieldset className="cols-4">
        <legend>{t('Identificación')}</legend>
        <Field label={t('Tipo de documento')}>
          <select value={v.document_type} onChange={(e) => set('document_type', e.target.value)}>
            {types.data?.map((d) => (
              <option key={d.code} value={d.code}>
                {d.code} · {d.name}
              </option>
            ))}
          </select>
        </Field>
        <Field label={t('Número de documento')}>
          <input required pattern="[A-Za-z0-9\-]{4,20}" value={v.document_number} onChange={(e) => set('document_number', e.target.value)} />
        </Field>
      </fieldset>
      <fieldset className="cols-4">
        <legend>{t('Nombre')}</legend>
        <Field label={t('Primer nombre')}>
          <input required maxLength={60} value={v.first_name} onChange={(e) => set('first_name', e.target.value)} />
        </Field>
        <Field label={t('Segundo nombre')}>
          <input maxLength={60} {...opt('middle_name')} />
        </Field>
        <Field label={t('Primer apellido')}>
          <input required maxLength={60} value={v.first_surname} onChange={(e) => set('first_surname', e.target.value)} />
        </Field>
        <Field label={t('Segundo apellido')}>
          <input maxLength={60} {...opt('second_surname')} />
        </Field>
      </fieldset>
      <fieldset className="cols-4">
        <legend>{t('Datos para RIPS')}</legend>
        <Field label={t('Fecha de nacimiento')}>
          <input type="date" required min="1900-01-01" max={today} value={v.birth_date} onChange={(e) => set('birth_date', e.target.value)} />
        </Field>
        <Field label={t('Sexo')} hint={t('Tabla Sexo de RIPS')}>
          <select value={v.sex} onChange={(e) => set('sex', e.target.value as Input['sex'])}>
            <option value="F">{t('F · Femenino')}</option>
            <option value="M">{t('M · Masculino')}</option>
            <option value="I">{t('I · Indeterminado o intersexual')}</option>
          </select>
        </Field>
        <Field label={t('País de residencia')} hint={t('Código ISO 3166-1 numérico; 170 es Colombia')}>
          <input required pattern="[0-9]{3}" value={v.country_code ?? ''} onChange={(e) => set('country_code', e.target.value)} />
        </Field>
        <Field label={t('Municipio de residencia')} hint={t('Código DIVIPOLA de 5 dígitos; obligatorio si reside en Colombia')}>
          <input pattern="[0-9]{5}" required={v.country_code === '170'} {...opt('municipality_code')} />
        </Field>
      </fieldset>
      <fieldset className="cols-3">
        <legend>{t('Contacto')}</legend>
        <Field label={t('Dirección')}>
          <input maxLength={200} {...opt('address')} />
        </Field>
        <Field label={t('Teléfono')}>
          <input type="tel" {...opt('phone')} />
        </Field>
        <Field label={t('Correo')}>
          <input type="email" {...opt('email')} />
        </Field>
      </fieldset>
      <div className="form-actions">
        <ErrorBox error={props.error} />
        <button type="submit" className="primary" disabled={props.pending}>
          {props.submitLabel}
        </button>
      </div>
    </form>
  )
}
