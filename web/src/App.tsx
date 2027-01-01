import { Navigate, Route, Routes } from 'react-router'
import { PayersPage } from './admin/PayersPage'
import { AgendasPage } from './scheduling/AgendasPage'
import { AppointmentsPage } from './scheduling/AppointmentsPage'
import { OpportunityPage } from './scheduling/OpportunityPage'
import { SitesPage } from './admin/SitesPage'
import { UserPage } from './admin/UserPage'
import { UsersPage } from './admin/UsersPage'
import { AuditPage } from './audit/AuditPage'
import { EmergencyReviewPage } from './audit/EmergencyReviewPage'
import { AuthProvider, useSignedIn } from './auth/AuthContext'
import { LoginPage } from './auth/LoginPage'
import { EncounterPage } from './encounters/EncounterPage'
import { WristbandPage } from './encounters/WristbandPage'
import { PrescriptionPrintPage } from './orders/PrescriptionPrintPage'
import { EpicrisisPage } from './records/EpicrisisPage'
import { AccidentPage } from './accidents/AccidentPage'
import { AccidentsPage } from './accidents/AccidentsPage'
import { SurgeryBoardPage } from './surgery/SurgeryBoardPage'
import { SurgeryPage } from './surgery/SurgeryPage'
import { SurgeryReportPage } from './surgery/SurgeryReportPage'
import { InventoryPage } from './inventory/InventoryPage'
import { PharmacyPage } from './pharmacy/PharmacyPage'
import { KitsPage } from './surgery/KitsPage'
import { LabPage } from './lab/LabPage'
import { ImagingPage } from './imaging/ImagingPage'
import { PurchasingPage } from './purchasing/PurchasingPage'
import { TraceabilityPage } from './traceability/TraceabilityPage'
import { ContractsPage } from './contracts/ContractsPage'
import { AccountsPage } from './billing/AccountsPage'
import { ReceivablesPage } from './billing/ReceivablesPage'
import { MyEncountersPage, SiteEncountersPage } from './encounters/WorklistPages'
import { useLang } from './i18n'
import { Home, Shell } from './layout/Shell'
import { PatientPage } from './patients/PatientPage'
import { PatientsPage } from './patients/PatientsPage'
import { RegisterPatientPage } from './patients/RegisterPatientPage'
import { RecordPage } from './records/RecordPage'
import { Loading } from './ui/ui'
import { EmergencyPage } from './encounters/EmergencyPage'
import { EmergencyTimesPage } from './encounters/EmergencyTimesPage'
import { BedsPage } from './inpatient/BedsPage'
import { CensusPage } from './inpatient/CensusPage'
import { BedIndicatorsPage } from './inpatient/BedIndicatorsPage'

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
          <Route path="patients/:id/record" element={<RecordPage />} />
          <Route path="my" element={<MyEncountersPage />} />
          <Route path="encounters" element={<SiteEncountersPage />} />
          <Route path="encounters/:id" element={<EncounterPage />} />
          <Route path="encounters/:id/wristband" element={<WristbandPage />} />
          <Route path="encounters/:id/prescriptions/:pid" element={<PrescriptionPrintPage />} />
          <Route path="encounters/:id/epicrisis" element={<EpicrisisPage />} />
          <Route path="encounters/:id/accident" element={<AccidentPage />} />
          <Route path="accidents" element={<AccidentsPage />} />
          <Route path="surgery" element={<SurgeryBoardPage />} />
          <Route path="surgeries/:id" element={<SurgeryPage />} />
          <Route path="reports/surgery" element={<SurgeryReportPage />} />
          <Route path="inventory" element={<InventoryPage />} />
          <Route path="pharmacy" element={<PharmacyPage />} />
          <Route path="surgery-kits" element={<KitsPage />} />
          <Route path="lab" element={<LabPage />} />
          <Route path="imaging" element={<ImagingPage />} />
          <Route path="purchasing" element={<PurchasingPage />} />
          <Route path="traceability" element={<TraceabilityPage />} />
          <Route path="contracts" element={<ContractsPage />} />
          <Route path="accounts" element={<AccountsPage />} />
          <Route path="receivables" element={<ReceivablesPage />} />
          <Route path="emergency-access" element={<EmergencyReviewPage />} />
          <Route path="audit" element={<AuditPage />} />
          <Route path="admin/users" element={<UsersPage />} />
          <Route path="admin/users/:id" element={<UserPage />} />
          <Route path="admin/sites" element={<SitesPage />} />
          <Route path="payers" element={<PayersPage />} />
          <Route path="appointments" element={<AppointmentsPage />} />
          <Route path="agendas" element={<AgendasPage />} />
          <Route path="reports/opportunity" element={<OpportunityPage />} />
          <Route path="emergency" element={<EmergencyPage />} />
          <Route path="reports/emergency" element={<EmergencyTimesPage />} />
          <Route path="beds" element={<BedsPage />} />
          <Route path="reports/census" element={<CensusPage />} />
          <Route path="reports/beds" element={<BedIndicatorsPage />} />
          <Route path="*" element={<Navigate to="/" replace />} />
        </Route>
      </Routes>
    </AuthProvider>
  )
}
