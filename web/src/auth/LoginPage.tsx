import { useMutation } from '@tanstack/react-query'
import QRCode from 'qrcode'
import { useState, type FormEvent } from 'react'
import { api, unwrap } from '../api/client'
import { start } from '../api/session'
import { t } from '../i18n'
import { ErrorBox, Field } from '../ui/ui'
import { DEMO, DEMO_CODE, DEMO_PASSWORD, PERSONAS } from './demo'

type Step =
  | { kind: 'credentials' }
  | { kind: 'setup'; challenge: string; secret: string; qr: string }
  | { kind: 'code'; challenge: string }

// Entrada en dos pasos: contraseña y código de la app de autenticación. La
// primera vez se configura la app con el código QR (TOTP, RFC 6238).
export function LoginPage() {
  const [step, setStep] = useState<Step>({ kind: 'credentials' })
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [code, setCode] = useState('')

  const login = useMutation({
    mutationFn: async () => {
      const r = unwrap(await api.POST('/v1/auth/login', { body: { email, password } }))
      setPassword('')
      if (r.mfa_enrolled) return setStep({ kind: 'code', challenge: r.challenge })
      const s = unwrap(await api.POST('/v1/auth/mfa/setup', { body: { challenge: r.challenge } }))
      const qr = await QRCode.toDataURL(s.otpauth_uri, { margin: 1, width: 200 })
      setStep({ kind: 'setup', challenge: r.challenge, secret: s.secret, qr })
    },
  })

  const verify = useMutation({
    mutationFn: async (challenge: string) => {
      start(unwrap(await api.POST('/v1/auth/mfa/verify', { body: { challenge, code } })))
    },
    onError: () => setCode(''),
  })

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (step.kind === 'credentials') login.mutate()
    else verify.mutate(step.challenge)
  }

  const restart = () => {
    setStep({ kind: 'credentials' })
    setCode('')
    login.reset()
    verify.reset()
  }

  return (
    <main className="login">
      <form onSubmit={submit} className="card" aria-labelledby="login-title">
        <p className="brand" aria-hidden="true">
          Galeno
        </p>
        <h1 id="login-title">{t('Entrar')}</h1>
        {step.kind === 'credentials' && (
          <>
            {DEMO && (
              <fieldset className="personas">
                <legend>{t('Demo: entra como')}</legend>
                {PERSONAS.map((p) => (
                  <button key={p.email} type="button" aria-pressed={email === p.email}
                    onClick={() => {
                      setEmail(p.email)
                      setPassword(DEMO_PASSWORD)
                    }}>
                    <strong>{p.label()}</strong> <span>{p.name}</span>
                  </button>
                ))}
              </fieldset>
            )}
            <Field label={t('Correo')}>
              <input type="email" autoComplete="username" required value={email} onChange={(e) => setEmail(e.target.value)} />
            </Field>
            <Field label={t('Contraseña')}>
              <input type="password" autoComplete="current-password" required value={password}
                onChange={(e) => setPassword(e.target.value)} />
            </Field>
            <ErrorBox error={login.error} />
            <button type="submit" className="primary" disabled={login.isPending}>
              {t('Continuar')}
            </button>
          </>
        )}
        {step.kind !== 'credentials' && (
          <>
            {step.kind === 'setup' && (
              <div className="setup">
                <p>{t('Es tu primera entrada: escanea el código con tu app de autenticación (por ejemplo, la de tu teléfono).')}</p>
                <img src={step.qr} width={200} height={200} alt={t('Código QR para la app de autenticación')} />
                <p>
                  {t('Si no puedes escanearlo, escribe esta clave en la app:')} <code className="secret">{step.secret}</code>
                </p>
              </div>
            )}
            {DEMO && (
              <p className="demo-code">
                {t('Código de la demo:')} <code>{DEMO_CODE}</code>
              </p>
            )}
            <Field label={t('Código de 6 dígitos')} hint={t('El que muestra ahora tu app de autenticación')}>
              <input inputMode="numeric" autoComplete="one-time-code" pattern="[0-9]{6}" maxLength={6} required autoFocus
                value={code} onChange={(e) => setCode(e.target.value.replace(/\D/g, ''))} />
            </Field>
            <ErrorBox error={verify.error} />
            <button type="submit" className="primary" disabled={verify.isPending}>
              {t('Entrar')}
            </button>
            <button type="button" className="link" onClick={restart}>
              {t('Volver')}
            </button>
          </>
        )}
      </form>
      <p className="note">{t('Datos ficticios. Proyecto de portafolio.')}</p>
    </main>
  )
}
