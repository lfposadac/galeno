package records

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUnitsInWords(t *testing.T) {
	cases := map[int]string{
		1: "uno", 7: "siete", 15: "quince", 16: "dieciséis", 21: "veintiuno", 22: "veintidós", 30: "treinta",
		31: "treinta y uno", 45: "cuarenta y cinco", 99: "noventa y nueve", 100: "cien", 101: "ciento uno",
		120: "ciento veinte", 500: "quinientos", 999: "novecientos noventa y nueve", 1000: "mil",
		1001: "mil uno", 2000: "dos mil", 21000: "", 9999: "nueve mil novecientos noventa y nueve", 0: "", -3: "",
	}
	for n, want := range cases {
		assert.Equal(t, want, unitsInWords(n), "%d", n)
	}
}
