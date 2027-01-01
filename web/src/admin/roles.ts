import { t } from '../i18n'

export const roleLabel = (r: string) =>
  ({
    doctor: t('Médico'),
    nurse: t('Enfermero profesional'),
    nursing_assistant: t('Auxiliar de enfermería'),
    lab_scientist: t('Bacteriólogo'),
    pharmacist: t('Químico farmacéutico'),
    pharmacy_technician: t('Auxiliar de farmacia'),
    imaging_technologist: t('Tecnólogo de imágenes'),
    admissions: t('Admisiones'),
    billing: t('Facturación'),
    claims_auditor: t('Auditor de cuentas'),
    receivables: t('Cartera'),
    accounting: t('Contabilidad'),
    purchasing: t('Compras'),
    human_resources: t('Talento humano'),
    legal: t('Jurídica'),
    management: t('Gerencia'),
    internal_audit: t('Auditoría interna'),
    system_admin: t('Administración del sistema'),
  })[r] ?? r
