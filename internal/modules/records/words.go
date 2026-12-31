package records

import "strings"

// unitsInWords escribe en letras un número de 1 a 9 999, como pide la fórmula
// médica para el total de unidades (Decreto 780 de 2016, art. 2.5.3.10.16).
func unitsInWords(n int) string {
	if n <= 0 || n > 9999 {
		return ""
	}
	var parts []string
	if th := n / 1000; th > 0 {
		if th == 1 {
			parts = append(parts, "mil")
		} else {
			parts = append(parts, below100(th, false)+" mil")
		}
		n %= 1000
	}
	if n > 0 {
		parts = append(parts, below1000(n))
	}
	return strings.Join(parts, " ")
}

var (
	units = []string{"", "uno", "dos", "tres", "cuatro", "cinco", "seis", "siete", "ocho", "nueve",
		"diez", "once", "doce", "trece", "catorce", "quince", "dieciséis", "diecisiete", "dieciocho", "diecinueve",
		"veinte", "veintiuno", "veintidós", "veintitrés", "veinticuatro", "veinticinco", "veintiséis", "veintisiete", "veintiocho", "veintinueve"}
	tens     = []string{"", "", "", "treinta", "cuarenta", "cincuenta", "sesenta", "setenta", "ochenta", "noventa"}
	hundreds = []string{"", "ciento", "doscientos", "trescientos", "cuatrocientos", "quinientos", "seiscientos", "setecientos", "ochocientos", "novecientos"}
)

func below1000(n int) string {
	if n == 100 {
		return "cien"
	}
	h, r := n/100, n%100
	switch {
	case h == 0:
		return below100(r, true)
	case r == 0:
		return hundreds[h]
	}
	return hundreds[h] + " " + below100(r, true)
}

// below100: «uno» al final del número; delante de «mil», «un» («veintiún mil»).
func below100(n int, last bool) string {
	var w string
	if n < 30 {
		w = units[n]
	} else if u := n % 10; u == 0 {
		w = tens[n/10]
	} else {
		w = tens[n/10] + " y " + units[u]
	}
	if !last {
		switch {
		case strings.HasSuffix(w, "veintiuno"):
			w = strings.TrimSuffix(w, "veintiuno") + "veintiún"
		case strings.HasSuffix(w, "uno"):
			w = strings.TrimSuffix(w, "uno") + "un"
		}
	}
	return w
}
