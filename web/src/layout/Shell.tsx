import { NavLink, Outlet } from 'react-router'
import { useAuth } from '../auth/AuthContext'
import { setLang, t, useLang } from '../i18n'

export function Shell() {
  const { user, sites, site, chooseSite, can, signOut } = useAuth()
  const lang = useLang()
  return (
    <div className="shell">
      <a className="skip" href="#main">
        {t('Ir al contenido')}
      </a>
      <header className="top">
        <span className="brand">Galeno</span>
        <nav aria-label={t('Secciones')}>
          {(can('clinical.write') || can('nursing.write')) && <NavLink to="/my">{t('Mis atenciones')}</NavLink>}
          {can('admissions.manage') && <NavLink to="/encounters">{t('Atenciones')}</NavLink>}
          {can('patients.read') && <NavLink to="/patients">{t('Pacientes')}</NavLink>}
          {can('audit.read') && <NavLink to="/emergency-access">{t('Accesos de emergencia')}</NavLink>}
          {can('audit.read') && <NavLink to="/audit">{t('Bitácora')}</NavLink>}
          {can('users.manage') && <NavLink to="/admin/users">{t('Personal')}</NavLink>}
          {can('sites.manage') && <NavLink to="/admin/sites">{t('Sedes')}</NavLink>}
        </nav>
        <div className="session">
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
            <span className="site">{sites[0]?.name ?? t('Sin sede asignada')}</span>
          )}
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
