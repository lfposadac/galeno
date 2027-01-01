package records

// Escalas de riesgo calculadas por el servidor. Las tablas vienen de las
// publicaciones originales y su versión queda en cada registro:
//
//   - SOFA: Vincent JL et al. The SOFA (Sepsis-related Organ Failure Assessment)
//     score to describe organ dysfunction/failure. Intensive Care Med.
//     1996;22:707-10.
//   - APACHE II: Knaus WA, Draper EA, Wagner DP, Zimmerman JE. APACHE II: a
//     severity of disease classification system. Crit Care Med.
//     1985;13:818-29.
//
// Son funciones puras: la misma entrada da siempre el mismo puntaje.

const (
	SOFAVersion     = "vincent-1996"
	ApacheIIVersion = "knaus-1985"
)

// SOFAInput son los valores más alterados del periodo evaluado.
type SOFAInput struct {
	PaO2               float64 `json:"pao2_mmhg"`
	FiO2               float64 `json:"fio2"`
	RespiratorySupport bool    `json:"respiratory_support"`
	Platelets          float64 `json:"platelets_k_ul"`
	Bilirubin          float64 `json:"bilirubin_mg_dl"`
	MAP                float64 `json:"map_mmhg"`
	// Vasopresores administrados por al menos una hora, en µg/kg/min.
	Dopamine       float64  `json:"dopamine_ug_kg_min"`
	Dobutamine     float64  `json:"dobutamine_ug_kg_min"`
	Epinephrine    float64  `json:"epinephrine_ug_kg_min"`
	Norepinephrine float64  `json:"norepinephrine_ug_kg_min"`
	GCS            int      `json:"gcs"`
	Creatinine     float64  `json:"creatinine_mg_dl"`
	UrineOutput    *float64 `json:"urine_output_ml_day"`
}

func (in SOFAInput) validate() error {
	switch {
	case in.PaO2 < 20 || in.PaO2 > 700:
		return bad("PaO2 fuera de rango", "Entre 20 y 700 mmHg")
	case in.FiO2 < 0.21 || in.FiO2 > 1:
		return bad("FiO2 fuera de rango", "Entre 0,21 y 1")
	case in.Platelets < 0 || in.Platelets > 2000:
		return bad("Plaquetas fuera de rango", "En miles por µL, entre 0 y 2000")
	case in.Bilirubin < 0 || in.Bilirubin > 80:
		return bad("Bilirrubina fuera de rango", "Entre 0 y 80 mg/dL")
	case in.MAP < 10 || in.MAP > 250:
		return bad("Presión arterial media fuera de rango", "Entre 10 y 250 mmHg")
	case in.Dopamine < 0 || in.Dobutamine < 0 || in.Epinephrine < 0 || in.Norepinephrine < 0,
		in.Dopamine > 50 || in.Dobutamine > 50 || in.Epinephrine > 5 || in.Norepinephrine > 5:
		return bad("Dosis de vasopresor fuera de rango", "En µg/kg/min")
	case in.GCS < 3 || in.GCS > 15:
		return bad("Glasgow fuera de rango", "Entre 3 y 15")
	case in.Creatinine < 0 || in.Creatinine > 30:
		return bad("Creatinina fuera de rango", "Entre 0 y 30 mg/dL")
	case in.UrineOutput != nil && (*in.UrineOutput < 0 || *in.UrineOutput > 20000):
		return bad("Diuresis fuera de rango", "Entre 0 y 20.000 mL/día")
	}
	return nil
}

// SOFA devuelve el puntaje de cada órgano (0 a 4) y el total (0 a 24).
func SOFA(in SOFAInput) (map[string]int, int) {
	// Cada órgano aparece aunque puntúe 0.
	c := map[string]int{"respiration": 0, "coagulation": 0, "liver": 0, "cardiovascular": 0, "cns": 0, "renal": 0}
	ratio := in.PaO2 / in.FiO2
	switch {
	case ratio < 100 && in.RespiratorySupport:
		c["respiration"] = 4
	case ratio < 200 && in.RespiratorySupport:
		c["respiration"] = 3
	case ratio < 300:
		c["respiration"] = 2
	case ratio < 400:
		c["respiration"] = 1
	}
	switch {
	case in.Platelets < 20:
		c["coagulation"] = 4
	case in.Platelets < 50:
		c["coagulation"] = 3
	case in.Platelets < 100:
		c["coagulation"] = 2
	case in.Platelets < 150:
		c["coagulation"] = 1
	}
	switch {
	case in.Bilirubin >= 12:
		c["liver"] = 4
	case in.Bilirubin >= 6:
		c["liver"] = 3
	case in.Bilirubin >= 2:
		c["liver"] = 2
	case in.Bilirubin >= 1.2:
		c["liver"] = 1
	}
	switch {
	case in.Dopamine > 15 || in.Epinephrine > 0.1 || in.Norepinephrine > 0.1:
		c["cardiovascular"] = 4
	case in.Dopamine > 5 || in.Epinephrine > 0 || in.Norepinephrine > 0:
		c["cardiovascular"] = 3
	case in.Dopamine > 0 || in.Dobutamine > 0:
		c["cardiovascular"] = 2
	case in.MAP < 70:
		c["cardiovascular"] = 1
	}
	switch {
	case in.GCS < 6:
		c["cns"] = 4
	case in.GCS <= 9:
		c["cns"] = 3
	case in.GCS <= 12:
		c["cns"] = 2
	case in.GCS <= 14:
		c["cns"] = 1
	}
	renal := 0
	switch {
	case in.Creatinine >= 5:
		renal = 4
	case in.Creatinine >= 3.5:
		renal = 3
	case in.Creatinine >= 2:
		renal = 2
	case in.Creatinine >= 1.2:
		renal = 1
	}
	if in.UrineOutput != nil {
		switch {
		case *in.UrineOutput < 200:
			renal = 4
		case *in.UrineOutput < 500:
			renal = max(renal, 3)
		}
	}
	c["renal"] = renal
	return c, sum(c)
}

// ApacheIIInput son los peores valores de las primeras 24 horas en la UCI.
type ApacheIIInput struct {
	Temperature     float64  `json:"temperature_c"`
	MAP             float64  `json:"map_mmhg"`
	HeartRate       float64  `json:"heart_rate"`
	RespiratoryRate float64  `json:"respiratory_rate"`
	FiO2            float64  `json:"fio2"`
	PaO2            *float64 `json:"pao2_mmhg"`
	AaDO2           *float64 `json:"aado2_mmhg"`
	// pH arterial, o bicarbonato sérico si no hay gases.
	ArterialPH *float64 `json:"arterial_ph"`
	HCO3       *float64 `json:"hco3_mmol_l"`
	Sodium     float64  `json:"sodium_mmol_l"`
	Potassium  float64  `json:"potassium_mmol_l"`
	Creatinine float64  `json:"creatinine_mg_dl"`
	// Falla renal aguda: duplica el puntaje de la creatinina.
	AcuteRenalFailure bool    `json:"acute_renal_failure"`
	Hematocrit        float64 `json:"hematocrit_pct"`
	WBC               float64 `json:"wbc_k_ul"`
	GCS               int     `json:"gcs"`
	// Insuficiencia orgánica grave o inmunosupresión: none, nonoperative
	// (no operado o posoperatorio urgente) o elective (posoperatorio programado).
	ChronicHealth string `json:"chronic_health"`
}

func (in ApacheIIInput) validate() error {
	switch {
	case in.Temperature < 20 || in.Temperature > 45:
		return bad("Temperatura fuera de rango", "Entre 20 y 45 °C")
	case in.MAP < 10 || in.MAP > 250:
		return bad("Presión arterial media fuera de rango", "Entre 10 y 250 mmHg")
	case in.HeartRate < 0 || in.HeartRate > 300:
		return bad("Frecuencia cardiaca fuera de rango", "Entre 0 y 300")
	case in.RespiratoryRate < 0 || in.RespiratoryRate > 80:
		return bad("Frecuencia respiratoria fuera de rango", "Entre 0 y 80")
	case in.FiO2 < 0.21 || in.FiO2 > 1:
		return bad("FiO2 fuera de rango", "Entre 0,21 y 1")
	case in.FiO2 >= 0.5 && (in.AaDO2 == nil || *in.AaDO2 < 0 || *in.AaDO2 > 800):
		return bad("Con FiO2 de 0,5 o más se usa el gradiente A-aDO2", "aado2_mmhg entre 0 y 800")
	case in.FiO2 < 0.5 && (in.PaO2 == nil || *in.PaO2 < 20 || *in.PaO2 > 700):
		return bad("Con FiO2 menor de 0,5 se usa la PaO2", "pao2_mmhg entre 20 y 700")
	case (in.ArterialPH == nil) == (in.HCO3 == nil):
		return bad("Envía el pH arterial o, si no hay gases, el bicarbonato", "arterial_ph o hco3_mmol_l, uno solo")
	case in.ArterialPH != nil && (*in.ArterialPH < 6.5 || *in.ArterialPH > 8):
		return bad("pH fuera de rango", "Entre 6,5 y 8")
	case in.HCO3 != nil && (*in.HCO3 < 1 || *in.HCO3 > 80):
		return bad("Bicarbonato fuera de rango", "Entre 1 y 80 mmol/L")
	case in.Sodium < 90 || in.Sodium > 200:
		return bad("Sodio fuera de rango", "Entre 90 y 200 mmol/L")
	case in.Potassium < 1 || in.Potassium > 10:
		return bad("Potasio fuera de rango", "Entre 1 y 10 mmol/L")
	case in.Creatinine < 0 || in.Creatinine > 30:
		return bad("Creatinina fuera de rango", "Entre 0 y 30 mg/dL")
	case in.Hematocrit < 5 || in.Hematocrit > 80:
		return bad("Hematocrito fuera de rango", "Entre 5 y 80 %")
	case in.WBC < 0 || in.WBC > 500:
		return bad("Leucocitos fuera de rango", "En miles por µL, entre 0 y 500")
	case in.GCS < 3 || in.GCS > 15:
		return bad("Glasgow fuera de rango", "Entre 3 y 15")
	case in.ChronicHealth != "none" && in.ChronicHealth != "nonoperative" && in.ChronicHealth != "elective":
		return bad("Estado de salud crónico inválido", "none, nonoperative o elective")
	}
	return nil
}

// band asigna puntos por tramos: el primer umbral que el valor alcanza.
type band struct {
	min    float64
	points int
}

func score(v float64, bands []band, below int) int {
	for _, b := range bands {
		if v >= b.min {
			return b.points
		}
	}
	return below
}

// ApacheII devuelve los puntos de cada variable, la edad y la salud crónica,
// y el total. La edad son los años cumplidos en la fecha de la medición.
func ApacheII(in ApacheIIInput, age int) (map[string]int, int) {
	c := map[string]int{
		"temperature":      score(in.Temperature, []band{{41, 4}, {39, 3}, {38.5, 1}, {36, 0}, {34, 1}, {32, 2}, {30, 3}}, 4),
		"map":              score(in.MAP, []band{{160, 4}, {130, 3}, {110, 2}, {70, 0}, {50, 2}}, 4),
		"heart_rate":       score(in.HeartRate, []band{{180, 4}, {140, 3}, {110, 2}, {70, 0}, {55, 2}, {40, 3}}, 4),
		"respiratory_rate": score(in.RespiratoryRate, []band{{50, 4}, {35, 3}, {25, 1}, {12, 0}, {10, 1}, {6, 2}}, 4),
		"sodium":           score(in.Sodium, []band{{180, 4}, {160, 3}, {155, 2}, {150, 1}, {130, 0}, {120, 2}, {111, 3}}, 4),
		"potassium":        score(in.Potassium, []band{{7, 4}, {6, 3}, {5.5, 1}, {3.5, 0}, {3, 1}, {2.5, 2}}, 4),
		"hematocrit":       score(in.Hematocrit, []band{{60, 4}, {50, 2}, {46, 1}, {30, 0}, {20, 2}}, 4),
		"wbc":              score(in.WBC, []band{{40, 4}, {20, 2}, {15, 1}, {3, 0}, {1, 2}}, 4),
		"gcs":              15 - in.GCS,
	}
	if in.FiO2 >= 0.5 {
		c["oxygenation"] = score(*in.AaDO2, []band{{500, 4}, {350, 3}, {200, 2}}, 0)
	} else {
		switch p := *in.PaO2; {
		case p > 70:
			c["oxygenation"] = 0
		case p >= 61:
			c["oxygenation"] = 1
		case p >= 55:
			c["oxygenation"] = 3
		default:
			c["oxygenation"] = 4
		}
	}
	if in.ArterialPH != nil {
		c["acid_base"] = score(*in.ArterialPH, []band{{7.7, 4}, {7.6, 3}, {7.5, 1}, {7.33, 0}, {7.25, 2}, {7.15, 3}}, 4)
	} else {
		c["acid_base"] = score(*in.HCO3, []band{{52, 4}, {41, 3}, {32, 1}, {22, 0}, {18, 2}, {15, 3}}, 4)
	}
	creat := score(in.Creatinine, []band{{3.5, 4}, {2, 3}, {1.5, 2}, {0.6, 0}}, 2)
	if in.AcuteRenalFailure {
		creat *= 2
	}
	c["creatinine"] = creat
	c["age"] = score(float64(age), []band{{75, 6}, {65, 5}, {55, 3}, {45, 2}}, 0)
	c["chronic_health"] = map[string]int{"none": 0, "nonoperative": 5, "elective": 2}[in.ChronicHealth]
	return c, sum(c)
}

func sum(c map[string]int) int {
	t := 0
	for _, v := range c {
		t += v
	}
	return t
}
