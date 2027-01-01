package hl7_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/platform/hl7"
)

func TestEscapeRoundTrip(t *testing.T) {
	for _, s := range []string{`a|b^c&d~e\f`, "línea 1\nlínea 2", "normal"} {
		assert.Equal(t, s, hl7.Unescape(hl7.Escape(s)))
		assert.NotContains(t, hl7.Escape(s), "|")
	}
}

func TestBuildAndParse(t *testing.T) {
	var b hl7.Builder
	b.Add("MSH", "GALENO", "SEDE-1", "LIS", "LAB", "20261231120000", "", []string{"ORM", "O01"}, "ABC123", "P", "2.5.1")
	b.Add("PID", "1", "", []string{"1000000003", "", "", "", "CC"}, "", []string{"Pérez | López", "Ana"})
	msg := b.String()
	assert.True(t, strings.HasPrefix(msg, `MSH|^~\&|GALENO|SEDE-1|LIS|LAB|20261231120000||ORM^O01|ABC123|P|2.5.1`+"\r"))
	assert.Contains(t, msg, `PID|1||1000000003^^^^CC||Pérez \F\ López^Ana`)

	m, err := hl7.Parse(msg)
	require.NoError(t, err)
	assert.Equal(t, "ORM^O01", m.Type())
	assert.Equal(t, "ABC123", m.ControlID())
	pid := m.All("PID")[0]
	assert.Equal(t, "Pérez | López", pid.Component(5, 1), "el separador escapado vuelve a su valor")
	assert.Equal(t, "CC", pid.Component(3, 5))
	assert.Equal(t, "", pid.Component(20, 1))
}

func TestParseRejects(t *testing.T) {
	for _, raw := range []string{"", "PID|1", "MSH|^~|X", "MSH|^~\\&|A\rpid|1", strings.Repeat("x", 300<<10)} {
		_, err := hl7.Parse(raw)
		assert.ErrorIs(t, err, hl7.ErrInvalid, "%.20q", raw)
	}
	m, err := hl7.Parse("MSH|^~\\&|LIS||GALENO||20261231||ORU^R01|9|P|2.5.1\nOBX|1|NM|HGB^Hemoglobina||13.5|g/dL\n")
	require.NoError(t, err)
	assert.Len(t, m.All("OBX"), 1, "acepta saltos de línea")
}
