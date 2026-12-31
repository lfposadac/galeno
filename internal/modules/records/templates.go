package records

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Field es un campo de un modelo de historia.
type Field struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Type     string   `json:"type"` // text, number, select, date o computed
	Required bool     `json:"required,omitempty"`
	Unit     string   `json:"unit,omitempty"`
	Min      *float64 `json:"min,omitempty"`
	Max      *float64 `json:"max,omitempty"`
	Options  []string `json:"options,omitempty"`
	Formula  string   `json:"formula,omitempty"` // bmi o map
	Inputs   []string `json:"inputs,omitempty"`
}

// Template es una versión de un modelo de historia por especialidad.
type Template struct {
	Code      string  `json:"code"`
	Version   int     `json:"version"`
	Name      string  `json:"name"`
	Specialty string  `json:"specialty"`
	Kind      string  `json:"kind"`
	Active    bool    `json:"active"`
	Fields    []Field `json:"fields"`
}

// TemplateRef dice con qué modelo y versión se escribió una nota.
type TemplateRef struct {
	Code    string `json:"code"`
	Version int    `json:"version"`
}

func scanTemplate(r pgx.Row) (Template, error) {
	var t Template
	var fields []byte
	err := r.Scan(&t.Code, &t.Version, &t.Name, &t.Specialty, &t.Kind, &t.Active, &fields)
	if err == nil {
		err = json.Unmarshal(fields, &t.Fields)
	}
	return t, err
}

const templateCols = `code, version, name, specialty, kind, active, fields`

// Templates devuelve la última versión activa de cada modelo, opcionalmente de un tipo de nota.
func (s *Service) Templates(ctx context.Context, kind string) ([]Template, error) {
	rows, err := s.db.Query(ctx, `SELECT DISTINCT ON (code) `+templateCols+` FROM records.templates
		WHERE active AND ($1 = '' OR kind = $1) ORDER BY code, version DESC`, kind)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Template, error) { return scanTemplate(r) })
}

// TemplateVersion devuelve una versión exacta (también retirada), para leer notas viejas.
func (s *Service) TemplateVersion(ctx context.Context, code string, version int) (Template, error) {
	t, err := scanTemplate(s.db.QueryRow(ctx, `SELECT `+templateCols+` FROM records.templates WHERE code = $1 AND version = $2`, code, version))
	if errors.Is(err, pgx.ErrNoRows) {
		return t, errNotFound
	}
	return t, err
}

// applyTemplate valida los campos contra la versión del modelo y calcula las
// fórmulas. Devuelve lo que se guarda en la nota (nada si no usa modelo).
func (s *Service) applyTemplate(ctx context.Context, tx pgx.Tx, kind string, in *Input, now time.Time) (*string, *int, []byte, error) {
	if in.Template == nil {
		if len(in.Fields) > 0 {
			return nil, nil, nil, bad("Campos sin modelo", "Elige el modelo de historia que los define")
		}
		return nil, nil, nil, nil
	}
	t, err := scanTemplate(tx.QueryRow(ctx, `SELECT `+templateCols+` FROM records.templates WHERE code = $1 AND version = $2`,
		in.Template.Code, in.Template.Version))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, nil, bad("Modelo de historia no encontrado", "")
	}
	if err != nil {
		return nil, nil, nil, err
	}
	if !t.Active {
		return nil, nil, nil, bad("Ese modelo de historia fue retirado", "Usa la versión vigente")
	}
	if t.Kind != kind {
		return nil, nil, nil, bad("El modelo no corresponde a este tipo de nota", "")
	}
	values, err := fillTemplate(t, in.Fields, now)
	if err != nil {
		return nil, nil, nil, err
	}
	raw, _ := json.Marshal(values)
	return &t.Code, &t.Version, raw, nil
}

// fillTemplate valida y normaliza los valores, y calcula los campos de fórmula.
func fillTemplate(t Template, in map[string]string, now time.Time) (map[string]string, error) {
	known := map[string]bool{}
	for _, f := range t.Fields {
		known[f.Key] = true
	}
	for k := range in {
		if !known[k] {
			return nil, bad("Campo desconocido: "+k, "No está en el modelo "+t.Name)
		}
	}
	out := map[string]string{}
	numbers := map[string]float64{}
	for _, f := range t.Fields {
		if f.Type == "computed" {
			continue
		}
		v := strings.TrimSpace(in[f.Key])
		if v == "" {
			if f.Required {
				return nil, bad("Falta: "+f.Label, "Es obligatorio en "+t.Name)
			}
			continue
		}
		switch f.Type {
		case "number":
			n, err := strconv.ParseFloat(strings.ReplaceAll(v, ",", "."), 64)
			if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
				return nil, bad(f.Label+": escribe un número", "")
			}
			if (f.Min != nil && n < *f.Min) || (f.Max != nil && n > *f.Max) {
				return nil, bad(f.Label+" fuera de rango", rangeText(f))
			}
			numbers[f.Key] = n
			v = strconv.FormatFloat(n, 'f', -1, 64)
		case "select":
			if !slices.Contains(f.Options, v) {
				return nil, bad(f.Label+": opción inválida", strings.Join(f.Options, ", "))
			}
		case "date":
			d, err := time.Parse(time.DateOnly, v)
			if err != nil {
				return nil, bad(f.Label+": fecha inválida", "AAAA-MM-DD")
			}
			if d.After(now) {
				return nil, bad(f.Label+": la fecha no puede ser futura", "")
			}
		default:
			if utf8.RuneCountInString(v) > 2000 {
				return nil, bad(f.Label+": demasiado largo", "Hasta 2.000 caracteres")
			}
		}
		out[f.Key] = v
	}
	for _, f := range t.Fields {
		if f.Type != "computed" {
			continue
		}
		if v, ok := compute(f, numbers); ok {
			out[f.Key] = v
		}
	}
	return out, nil
}

// compute aplica una fórmula conocida; las fórmulas no se evalúan como texto.
func compute(f Field, n map[string]float64) (string, bool) {
	if len(f.Inputs) != 2 {
		return "", false
	}
	a, okA := n[f.Inputs[0]]
	b, okB := n[f.Inputs[1]]
	if !okA || !okB {
		return "", false
	}
	switch f.Formula {
	case "bmi": // peso (kg) / talla (m)²
		if b <= 0 {
			return "", false
		}
		return strconv.FormatFloat(math.Round(a/math.Pow(b/100, 2)*10)/10, 'f', 1, 64), true
	case "map": // (sistólica + 2 × diastólica) / 3
		return strconv.FormatFloat(math.Round((a+2*b)/3), 'f', 0, 64), true
	}
	return "", false
}

func rangeText(f Field) string {
	switch {
	case f.Min != nil && f.Max != nil:
		return fmt.Sprintf("Entre %g y %g %s", *f.Min, *f.Max, f.Unit)
	case f.Min != nil:
		return fmt.Sprintf("Mínimo %g %s", *f.Min, f.Unit)
	case f.Max != nil:
		return fmt.Sprintf("Máximo %g %s", *f.Max, f.Unit)
	}
	return ""
}
