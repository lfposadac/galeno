package access

// Role es un rol del personal (docs/roles.md). La base de datos acepta la misma
// lista; una prueba verifica que coincidan.
type Role string

const (
	Doctor           Role = "doctor"
	Nurse            Role = "nurse"
	NursingAssistant Role = "nursing_assistant"
	LabScientist     Role = "lab_scientist"
	Pharmacist       Role = "pharmacist"
	PharmacyTech     Role = "pharmacy_technician"
	ImagingTech      Role = "imaging_technologist"
	Admissions       Role = "admissions"
	Billing          Role = "billing"
	ClaimsAuditor    Role = "claims_auditor"
	Receivables      Role = "receivables"
	Accounting       Role = "accounting"
	Purchasing       Role = "purchasing"
	HumanResources   Role = "human_resources"
	Legal            Role = "legal"
	Management       Role = "management"
	InternalAudit    Role = "internal_audit"
	SystemAdmin      Role = "system_admin"
)

// Scope dice dónde se evalúa un permiso: en la sede de la petición o en
// cualquier sede (tareas de toda la institución).
type Scope int

const (
	AtSite Scope = iota
	Anywhere
)

// Permission es una acción concreta. Los módulos piden permisos, no roles.
type Permission struct {
	Name  string
	Scope Scope
}

var (
	ClinicalRead      = Permission{"clinical.read", AtSite}
	ClinicalWrite     = Permission{"clinical.write", AtSite}
	ClinicalOrder     = Permission{"clinical.order", AtSite}
	ClinicalPrescribe = Permission{"clinical.prescribe", AtSite}
	NursingWrite      = Permission{"nursing.write", AtSite}
	Triage            = Permission{"emergency.triage", AtSite}
	LabResults        = Permission{"lab.results", AtSite}
	ImagingPerform    = Permission{"imaging.perform", AtSite}
	PharmacyDispense  = Permission{"pharmacy.dispense", AtSite}
	ControlledDrugs   = Permission{"pharmacy.controlled", AtSite}
	PatientsRead      = Permission{"patients.read", AtSite}
	PatientsRegister  = Permission{"patients.register", AtSite}
	AdmissionsManage  = Permission{"admissions.manage", AtSite}
	BillingManage     = Permission{"billing.manage", AtSite}
	ClaimsReview      = Permission{"claims.review", Anywhere}
	ReceivablesManage = Permission{"receivables.manage", Anywhere}
	AccountingManage  = Permission{"accounting.manage", Anywhere}
	PurchasingManage  = Permission{"purchasing.manage", AtSite}
	InventoryManage   = Permission{"inventory.manage", AtSite}
	StaffManage       = Permission{"staff.manage", Anywhere}
	LegalManage       = Permission{"legal.manage", Anywhere}
	ReportsAggregate  = Permission{"reports.aggregate", Anywhere}
	AuditRead         = Permission{"audit.read", Anywhere}
	UsersManage       = Permission{"users.manage", Anywhere}
	SitesManage       = Permission{"sites.manage", Anywhere}
)

// grants es la tabla rol → permisos. Ningún rol administrativo lee notas
// clínicas, y la administración del sistema no ve historias clínicas.
var grants = map[Role][]Permission{
	Doctor:           {PatientsRead, ClinicalRead, ClinicalWrite, ClinicalOrder, ClinicalPrescribe, Triage},
	Nurse:            {PatientsRead, ClinicalRead, NursingWrite, Triage},
	NursingAssistant: {PatientsRead, NursingWrite},
	LabScientist:     {PatientsRead, LabResults},
	Pharmacist:       {PatientsRead, PharmacyDispense, ControlledDrugs, InventoryManage},
	PharmacyTech:     {PatientsRead, PharmacyDispense},
	ImagingTech:      {PatientsRead, ImagingPerform},
	Admissions:       {PatientsRead, PatientsRegister, AdmissionsManage},
	Billing:          {PatientsRead, BillingManage},
	ClaimsAuditor:    {ClaimsReview},
	Receivables:      {ReceivablesManage, ClaimsReview},
	Accounting:       {AccountingManage},
	Purchasing:       {PurchasingManage, InventoryManage},
	HumanResources:   {StaffManage},
	Legal:            {LegalManage},
	Management:       {ReportsAggregate},
	InternalAudit:    {AuditRead},
	SystemAdmin:      {UsersManage, SitesManage},
}

// Roles devuelve el catálogo en un orden estable.
func Roles() []Role {
	return []Role{Doctor, Nurse, NursingAssistant, LabScientist, Pharmacist, PharmacyTech, ImagingTech, Admissions, Billing, ClaimsAuditor,
		Receivables, Accounting, Purchasing, HumanResources, Legal, Management, InternalAudit, SystemAdmin}
}

// Grants devuelve los permisos de un rol.
func Grants(r Role) []Permission { return grants[r] }

func (r Role) valid() bool {
	_, ok := grants[r]
	return ok
}

func (r Role) has(p Permission) bool {
	for _, g := range grants[r] {
		if g.Name == p.Name {
			return true
		}
	}
	return false
}
