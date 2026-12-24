package access

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// La lista de roles de Go y el CHECK de la migración no pueden divergir.
func TestRolesMatchTheDatabase(t *testing.T) {
	sql, err := os.ReadFile("../../platform/database/migrations/0004_access.sql")
	require.NoError(t, err)
	block := regexp.MustCompile(`(?s)role IN \((.*?)\)\)`).FindSubmatch(sql)
	require.NotNil(t, block)
	var inDB []string
	for _, m := range regexp.MustCompile(`'([a-z_]+)'`).FindAllSubmatch(block[1], -1) {
		inDB = append(inDB, string(m[1]))
	}
	var inGo []string
	for _, r := range Roles() {
		inGo = append(inGo, string(r))
	}
	slices.Sort(inDB)
	slices.Sort(inGo)
	assert.Equal(t, inGo, inDB)
	assert.Len(t, grants, len(Roles()), "cada rol tiene su lista de permisos")
}

// Ningún rol administrativo ve historias clínicas (docs/roles.md).
func TestAdministrativeRolesHaveNoClinicalAccess(t *testing.T) {
	clinical := []Role{Doctor, Nurse}
	for _, r := range Roles() {
		if slices.Contains(clinical, r) {
			continue
		}
		for _, p := range Grants(r) {
			assert.False(t, strings.HasPrefix(p.Name, "clinical."), "%s no debe tener %s", r, p.Name)
		}
	}
	assert.False(t, SystemAdmin.has(ClinicalRead), "la administración del sistema no ve historias clínicas")
	assert.False(t, InternalAudit.has(UsersManage), "quien audita no administra usuarios")
	assert.False(t, SystemAdmin.has(AuditRead), "quien administra no audita su propio trabajo")
}

func TestNITCheckDigit(t *testing.T) {
	cases := map[string]int{
		"800197268": 4, // NIT de la DIAN, publicado en su sitio
		"900123456": 8, // ficticio, usado en las pruebas
	}
	for nit, dv := range cases {
		assert.Equal(t, dv, NITCheckDigit(nit), nit)
	}
}
