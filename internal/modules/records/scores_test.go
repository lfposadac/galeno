package records

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func f(v float64) *float64 { return &v }

func normalSOFA() SOFAInput {
	return SOFAInput{PaO2: 95, FiO2: 0.21, Platelets: 250, Bilirubin: 0.8, MAP: 85, GCS: 15, Creatinine: 0.9}
}

func TestSOFANormalIsZero(t *testing.T) {
	c, total := SOFA(normalSOFA())
	assert.Equal(t, 0, total)
	assert.Len(t, c, 6)
}

func TestSOFAThresholds(t *testing.T) {
	cases := []struct {
		name   string
		change func(*SOFAInput)
		organ  string
		want   int
	}{
		{"PaO2/FiO2 399", func(i *SOFAInput) { i.PaO2, i.FiO2 = 399, 1 }, "respiration", 1},
		{"PaO2/FiO2 400", func(i *SOFAInput) { i.PaO2, i.FiO2 = 400, 1 }, "respiration", 0},
		{"< 200 sin soporte se queda en 2", func(i *SOFAInput) { i.PaO2, i.FiO2 = 150, 1 }, "respiration", 2},
		{"< 200 con soporte", func(i *SOFAInput) { i.PaO2, i.FiO2, i.RespiratorySupport = 150, 1, true }, "respiration", 3},
		{"< 100 con soporte", func(i *SOFAInput) { i.PaO2, i.FiO2, i.RespiratorySupport = 60, 0.8, true }, "respiration", 4},
		{"plaquetas 149", func(i *SOFAInput) { i.Platelets = 149 }, "coagulation", 1},
		{"plaquetas 99", func(i *SOFAInput) { i.Platelets = 99 }, "coagulation", 2},
		{"plaquetas 49", func(i *SOFAInput) { i.Platelets = 49 }, "coagulation", 3},
		{"plaquetas 19", func(i *SOFAInput) { i.Platelets = 19 }, "coagulation", 4},
		{"bilirrubina 1,2", func(i *SOFAInput) { i.Bilirubin = 1.2 }, "liver", 1},
		{"bilirrubina 5,9", func(i *SOFAInput) { i.Bilirubin = 5.9 }, "liver", 2},
		{"bilirrubina 6", func(i *SOFAInput) { i.Bilirubin = 6 }, "liver", 3},
		{"bilirrubina 12", func(i *SOFAInput) { i.Bilirubin = 12 }, "liver", 4},
		{"PAM 69", func(i *SOFAInput) { i.MAP = 69 }, "cardiovascular", 1},
		{"dobutamina", func(i *SOFAInput) { i.Dobutamine = 10 }, "cardiovascular", 2},
		{"dopamina 5", func(i *SOFAInput) { i.Dopamine = 5 }, "cardiovascular", 2},
		{"dopamina 5,1", func(i *SOFAInput) { i.Dopamine = 5.1 }, "cardiovascular", 3},
		{"norepinefrina 0,1", func(i *SOFAInput) { i.Norepinephrine = 0.1 }, "cardiovascular", 3},
		{"norepinefrina 0,11", func(i *SOFAInput) { i.Norepinephrine = 0.11 }, "cardiovascular", 4},
		{"dopamina 15,1", func(i *SOFAInput) { i.Dopamine = 15.1 }, "cardiovascular", 4},
		{"Glasgow 14", func(i *SOFAInput) { i.GCS = 14 }, "cns", 1},
		{"Glasgow 10", func(i *SOFAInput) { i.GCS = 10 }, "cns", 2},
		{"Glasgow 6", func(i *SOFAInput) { i.GCS = 6 }, "cns", 3},
		{"Glasgow 5", func(i *SOFAInput) { i.GCS = 5 }, "cns", 4},
		{"creatinina 1,2", func(i *SOFAInput) { i.Creatinine = 1.2 }, "renal", 1},
		{"creatinina 3,4", func(i *SOFAInput) { i.Creatinine = 3.4 }, "renal", 2},
		{"creatinina 3,5", func(i *SOFAInput) { i.Creatinine = 3.5 }, "renal", 3},
		{"creatinina 5", func(i *SOFAInput) { i.Creatinine = 5 }, "renal", 4},
		{"diuresis 499", func(i *SOFAInput) { i.UrineOutput = f(499) }, "renal", 3},
		{"diuresis 199", func(i *SOFAInput) { i.UrineOutput = f(199) }, "renal", 4},
		{"la diuresis no baja lo que da la creatinina", func(i *SOFAInput) { i.Creatinine, i.UrineOutput = 6, f(450) }, "renal", 4},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := normalSOFA()
			tc.change(&in)
			c, total := SOFA(in)
			assert.Equal(t, tc.want, c[tc.organ])
			assert.Equal(t, tc.want, total, "solo cambia ese órgano")
		})
	}
}

func normalApache() ApacheIIInput {
	return ApacheIIInput{Temperature: 37, MAP: 90, HeartRate: 80, RespiratoryRate: 16, FiO2: 0.21, PaO2: f(90), ArterialPH: f(7.4),
		Sodium: 140, Potassium: 4, Creatinine: 1, Hematocrit: 40, WBC: 8, GCS: 15, ChronicHealth: "none"}
}

func TestApacheIINormalYoungIsZero(t *testing.T) {
	c, total := ApacheII(normalApache(), 30)
	assert.Equal(t, 0, total)
	assert.Len(t, c, 14)
}

func TestApacheIIThresholds(t *testing.T) {
	cases := []struct {
		name   string
		change func(*ApacheIIInput)
		item   string
		want   int
	}{
		{"temperatura 41", func(i *ApacheIIInput) { i.Temperature = 41 }, "temperature", 4},
		{"temperatura 38,5", func(i *ApacheIIInput) { i.Temperature = 38.5 }, "temperature", 1},
		{"temperatura 38,4", func(i *ApacheIIInput) { i.Temperature = 38.4 }, "temperature", 0},
		{"temperatura 35,9", func(i *ApacheIIInput) { i.Temperature = 35.9 }, "temperature", 1},
		{"temperatura 29,9", func(i *ApacheIIInput) { i.Temperature = 29.9 }, "temperature", 4},
		{"PAM 160", func(i *ApacheIIInput) { i.MAP = 160 }, "map", 4},
		{"PAM 110", func(i *ApacheIIInput) { i.MAP = 110 }, "map", 2},
		{"PAM 69", func(i *ApacheIIInput) { i.MAP = 69 }, "map", 2},
		{"PAM 49", func(i *ApacheIIInput) { i.MAP = 49 }, "map", 4},
		{"FC 140", func(i *ApacheIIInput) { i.HeartRate = 140 }, "heart_rate", 3},
		{"FC 54", func(i *ApacheIIInput) { i.HeartRate = 54 }, "heart_rate", 3},
		{"FC 39", func(i *ApacheIIInput) { i.HeartRate = 39 }, "heart_rate", 4},
		{"FR 25", func(i *ApacheIIInput) { i.RespiratoryRate = 25 }, "respiratory_rate", 1},
		{"FR 10", func(i *ApacheIIInput) { i.RespiratoryRate = 10 }, "respiratory_rate", 1},
		{"FR 5", func(i *ApacheIIInput) { i.RespiratoryRate = 5 }, "respiratory_rate", 4},
		{"PaO2 70", func(i *ApacheIIInput) { i.PaO2 = f(70) }, "oxygenation", 1},
		{"PaO2 60", func(i *ApacheIIInput) { i.PaO2 = f(60) }, "oxygenation", 3},
		{"PaO2 54", func(i *ApacheIIInput) { i.PaO2 = f(54) }, "oxygenation", 4},
		{"A-aDO2 350 con FiO2 0,6", func(i *ApacheIIInput) { i.FiO2, i.PaO2, i.AaDO2 = 0.6, nil, f(350) }, "oxygenation", 3},
		{"A-aDO2 199", func(i *ApacheIIInput) { i.FiO2, i.PaO2, i.AaDO2 = 0.5, nil, f(199) }, "oxygenation", 0},
		{"pH 7,32", func(i *ApacheIIInput) { i.ArterialPH = f(7.32) }, "acid_base", 2},
		{"pH 7,14", func(i *ApacheIIInput) { i.ArterialPH = f(7.14) }, "acid_base", 4},
		{"bicarbonato 17", func(i *ApacheIIInput) { i.ArterialPH, i.HCO3 = nil, f(17) }, "acid_base", 3},
		{"sodio 155", func(i *ApacheIIInput) { i.Sodium = 155 }, "sodium", 2},
		{"sodio 110", func(i *ApacheIIInput) { i.Sodium = 110 }, "sodium", 4},
		{"potasio 3,4", func(i *ApacheIIInput) { i.Potassium = 3.4 }, "potassium", 1},
		{"potasio 2,4", func(i *ApacheIIInput) { i.Potassium = 2.4 }, "potassium", 4},
		{"creatinina 2", func(i *ApacheIIInput) { i.Creatinine = 2 }, "creatinine", 3},
		{"creatinina 2 con falla renal aguda", func(i *ApacheIIInput) { i.Creatinine, i.AcuteRenalFailure = 2, true }, "creatinine", 6},
		{"creatinina 0,5", func(i *ApacheIIInput) { i.Creatinine = 0.5 }, "creatinine", 2},
		{"hematocrito 46", func(i *ApacheIIInput) { i.Hematocrit = 46 }, "hematocrit", 1},
		{"hematocrito 19", func(i *ApacheIIInput) { i.Hematocrit = 19 }, "hematocrit", 4},
		{"leucocitos 15", func(i *ApacheIIInput) { i.WBC = 15 }, "wbc", 1},
		{"leucocitos 0,9", func(i *ApacheIIInput) { i.WBC = 0.9 }, "wbc", 4},
		{"Glasgow 9", func(i *ApacheIIInput) { i.GCS = 9 }, "gcs", 6},
		{"crónico no operado", func(i *ApacheIIInput) { i.ChronicHealth = "nonoperative" }, "chronic_health", 5},
		{"crónico programado", func(i *ApacheIIInput) { i.ChronicHealth = "elective" }, "chronic_health", 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := normalApache()
			tc.change(&in)
			c, total := ApacheII(in, 30)
			assert.Equal(t, tc.want, c[tc.item])
			assert.Equal(t, tc.want, total)
		})
	}
}

func TestApacheIIAgePoints(t *testing.T) {
	for age, want := range map[int]int{44: 0, 45: 2, 54: 2, 55: 3, 64: 3, 65: 5, 74: 5, 75: 6, 90: 6} {
		c, _ := ApacheII(normalApache(), age)
		assert.Equal(t, want, c["age"], age)
	}
}

func TestScoreInputsAreValidated(t *testing.T) {
	bad := normalApache()
	bad.HCO3 = f(24) // pH y bicarbonato a la vez
	assert.Error(t, bad.validate())
	bad = normalApache()
	bad.FiO2, bad.AaDO2 = 0.6, nil
	assert.Error(t, bad.validate())
	assert.NoError(t, normalApache().validate())
	s := normalSOFA()
	s.GCS = 2
	assert.Error(t, s.validate())
	assert.NoError(t, normalSOFA().validate())
}
