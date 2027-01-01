import type React from 'react'
import { useState } from 'react'
import { NavLink, Outlet, useLocation } from 'react-router'
import { useAuth } from '../auth/AuthContext'
import { setLang, t, useLang } from '../i18n'

// Estructura de sistema clínico: navegación fija a la izquierda agrupada por
// tarea, y arriba siempre visible en qué sede y con qué usuario se trabaja.
export function Shell() {
  const { user, sites, site, chooseSite, can, signOut } = useAuth()
  const lang = useLang()
  // En pantallas angostas el menú se abre con un botón y se cierra al navegar.
  const { pathname } = useLocation()
  const [openedAt, setOpenedAt] = useState<string | null>(null)
  const menu = openedAt === pathname
  const setMenu = (open: boolean) => setOpenedAt(open ? pathname : null)
  const care = [
    can('emergency.triage') && <NavLink key="er" to="/emergency">{t('Urgencias')}</NavLink>,
    (can('clinical.write') || can('nursing.write')) && <NavLink key="my" to="/my">{t('Mis atenciones')}</NavLink>,
    can('admissions.manage') && <NavLink key="enc" to="/encounters">{t('Atenciones')}</NavLink>,
    can('patients.read') && <NavLink key="pat" to="/patients">{t('Pacientes')}</NavLink>,
    can('patients.read') && <NavLink key="beds" to="/beds">{t('Camas')}</NavLink>,
    can('patients.read') && <NavLink key="surgery" to="/surgery">{t('Cirugía')}</NavLink>,
    can('lab.results') && <NavLink key="lab" to="/lab">{t('Laboratorio')}</NavLink>,
    (can('imaging.perform') || can('clinical.write')) && <NavLink key="img" to="/imaging">{t('Imágenes')}</NavLink>,
    can('patients.read') && <NavLink key="appts" to="/appointments">{t('Citas')}</NavLink>,
    can('admissions.manage') && <NavLink key="agendas" to="/agendas">{t('Agendas')}</NavLink>,
    can('admissions.manage') && <NavLink key="opp" to="/reports/opportunity">{t('Oportunidad de citas')}</NavLink>,
    can('admissions.manage') && <NavLink key="census" to="/reports/census">{t('Censo diario')}</NavLink>,
    can('admissions.manage') && <NavLink key="accidents" to="/accidents">{t('Accidentes y eventos')}</NavLink>,
  ].filter(Boolean)
  const management = [
    can('reports.aggregate') && <NavLink key="ert" to="/reports/emergency">{t('Tiempos de urgencias')}</NavLink>,
    can('reports.aggregate') && <NavLink key="beds" to="/reports/beds">{t('Indicadores de camas')}</NavLink>,
    can('reports.aggregate') && <NavLink key="surgery" to="/reports/surgery">{t('Indicadores de cirugía')}</NavLink>,
  ].filter(Boolean)
  const supply = [
    can('pharmacy.dispense') && <NavLink key="rx" to="/pharmacy">{t('Dispensación')}</NavLink>,
    can('inventory.manage') && <NavLink key="inv" to="/inventory">{t('Inventario')}</NavLink>,
    can('inventory.manage') && <NavLink key="kits" to="/surgery-kits">{t('Carros quirúrgicos')}</NavLink>,
    can('purchasing.manage') && <NavLink key="buy" to="/purchasing">{t('Compras')}</NavLink>,
    can('inventory.manage') && <NavLink key="trace" to="/traceability">{t('Trazabilidad')}</NavLink>,
  ].filter(Boolean)
  const billing = [
    can('billing.manage') && <NavLink key="payers" to="/payers">{t('Pagadores')}</NavLink>,
    can('billing.manage') && <NavLink key="accounts" to="/accounts">{t('Cuentas')}</NavLink>,
    can('billing.manage') && <NavLink key="contracts" to="/contracts">{t('Contratos')}</NavLink>,
    can('receivables.manage') && <NavLink key="receivables" to="/receivables">{t('Cartera')}</NavLink>,
  ].filter(Boolean)
  const control = [
    can('audit.read') && <NavLink key="em" to="/emergency-access">{t('Accesos de emergencia')}</NavLink>,
    can('audit.read') && <NavLink key="audit" to="/audit">{t('Bitácora')}</NavLink>,
  ].filter(Boolean)
  const admin = [
    can('users.manage') && <NavLink key="users" to="/admin/users">{t('Personal')}</NavLink>,
    can('sites.manage') && <NavLink key="sites" to="/admin/sites">{t('Sedes')}</NavLink>,
  ].filter(Boolean)
  const group = (title: string, links: unknown[]) =>
    links.length > 0 && (
      <div className="nav-group">
        <p className="nav-title">{title}</p>
        {links as React.ReactNode[]}
      </div>
    )

  return (
    <div className="shell">
      <a className="skip" href="#main">
        {t('Ir al contenido')}
      </a>
      <aside className={menu ? 'side open' : 'side'}>
        <div className="side-bar">
          <NavLink to="/" className="brand" end>
            <span className="mark" aria-hidden="true">+</span> Galeno
          </NavLink>
          <button type="button" className="menu-toggle" aria-expanded={menu} aria-controls="side-nav" onClick={() => setMenu(!menu)}>
            {menu ? t('Cerrar') : t('Menú')}
          </button>
        </div>
        <nav id="side-nav" aria-label={t('Secciones')}>
          {group(t('Atención'), care)}
          {group(t('Farmacia, inventario y compras'), supply)}
          {group(t('Gerencia'), management)}
          {group(t('Facturación'), billing)}
          {group(t('Control'), control)}
          {group(t('Administración'), admin)}
        </nav>
        <p className="fiction">{t('Datos ficticios. Proyecto de portafolio.')}</p>
      </aside>
      <header className="top">
        <div className="where">
          <span className="label">{t('Sede')}</span>
          {sites.length > 1 ? (
            <label>
              <span className="sr-only">{t('Sede')}</span>
              <select value={site} onChange={(e) => chooseSite(e.target.value)}>
                {sites.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.name}
                  </option>
                ))}
              </select>
            </label>
          ) : (
            <strong className="site">{sites[0]?.name ?? t('Sin sede asignada')}</strong>
          )}
        </div>
        <div className="session">
          <span className="user">{user.full_name}</span>
          <button type="button" className="ghost" onClick={() => setLang(lang === 'es' ? 'en' : 'es')}
            aria-label={lang === 'es' ? 'Switch to English' : 'Cambiar a español'}>
            {lang === 'es' ? 'EN' : 'ES'}
          </button>
          <button type="button" className="ghost" onClick={() => void signOut()}>
            {t('Salir')}
          </button>
        </div>
      </header>
      <main id="main" tabIndex={-1}>
        <Outlet />
      </main>
    </div>
  )
}

export function Home() {
  const { can, user } = useAuth()
  return (
    <section>
      <h1>{t('Hola, {name}', { name: user.full_name })}</h1>
      {!can('patients.read') && !can('audit.read') && !can('users.manage') && <p>{t('Tu rol en esta sede no da acceso a la consola clínica.')}</p>}
    </section>
  )
}
