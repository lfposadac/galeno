import { Navigate, Route, Routes } from 'react-router'
import { AuthProvider, useSignedIn } from './auth/AuthContext'
import { LoginPage } from './auth/LoginPage'
import { useLang } from './i18n'
import { Home, Shell } from './layout/Shell'
import { PatientPage } from './patients/PatientPage'
import { PatientsPage } from './patients/PatientsPage'
import { RegisterPatientPage } from './patients/RegisterPatientPage'
import { Loading } from './ui/ui'

export function App() {
  useLang()
  const signedIn = useSignedIn()
  if (!signedIn) return <LoginPage />
  return (
    <AuthProvider loading={<Loading />}>
      <Routes>
        <Route element={<Shell />}>
          <Route index element={<Home />} />
          <Route path="patients" element={<PatientsPage />} />
          <Route path="patients/new" element={<RegisterPatientPage />} />
          <Route path="patients/:id" element={<PatientPage />} />
          <Route path="*" element={<Navigate to="/" replace />} />
        </Route>
      </Routes>
    </AuthProvider>
  )
}
