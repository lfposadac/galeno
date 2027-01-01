package lab

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Plantillas de informe: cultivo (microbiología) y descripción (patología).

// Susceptibility es la interpretación de un antibiótico para un aislamiento.
type Susceptibility struct {
	Antibiotic     string   `json:"antibiotic"`
	Name           string   `json:"name"`
	MIC            *float64 `json:"mic"`
	Interpretation string   `json:"interpretation"`
}

// Isolate es un microorganismo aislado con su recuento y antibiograma.
type Isolate struct {
	Position         int              `json:"position"`
	Organism         string           `json:"organism"`
	Count            string           `json:"count"`
	Susceptibilities []Susceptibility `json:"susceptibilities"`
}

// Narrative es la descripción de patología.
type Narrative struct {
	Macroscopic string `json:"macroscopic"`
	Microscopic string `json:"microscopic"`
	Diagnosis   string `json:"diagnosis"`
}

type SusceptibilityInput struct {
	Antibiotic     string   `json:"antibiotic"`
	MIC            *float64 `json:"mic"`
	Interpretation string   `json:"interpretation"`
}

type IsolateInput struct {
	Organism         string                `json:"organism"`
	Count            string                `json:"count"`
	Susceptibilities []SusceptibilityInput `json:"susceptibilities"`
}

// Antibiotic es un antibiótico del catálogo del antibiograma.
type Antibiotic struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Version string `json:"version"`
}

// Antibiotics devuelve el catálogo de antibióticos.
func (s *Service) Antibiotics(ctx context.Context) ([]Antibiotic, error) {
	rows, err := s.db.Query(ctx, `SELECT code, name, version FROM reference.antibiotics ORDER BY name`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Antibiotic])
}

const maxIsolates = 5

// enterReport guarda lo que la plantilla del examen pide además de los
// parámetros: aislamientos y antibiograma, o la descripción de patología.
func enterReport(ctx context.Context, tx pgx.Tx, resultID string, t Test, values []ValueInput, in ResultInput) error {
	switch t.ReportKind {
	case "culture":
		if in.Narrative != nil {
			return bad("Un cultivo no lleva descripción de patología", "")
		}
		growth := ""
		for _, v := range values {
			if strings.EqualFold(strings.TrimSpace(v.Parameter), "GROWTH") {
				growth = strings.TrimSpace(v.Value)
			}
		}
		if strings.EqualFold(growth, "Sin crecimiento") {
			if len(in.Isolates) > 0 {
				return bad("Sin crecimiento no lleva aislamientos", "")
			}
			return nil
		}
		if len(in.Isolates) == 0 || len(in.Isolates) > maxIsolates {
			return bad("Indica de uno a cinco microorganismos aislados", "")
		}
		for i, iso := range in.Isolates {
			org, count := strings.TrimSpace(iso.Organism), strings.TrimSpace(iso.Count)
			if !textBetween(org, 3, 120) || !textBetween(count, 1, 40) {
				return bad("Cada aislamiento lleva el microorganismo y el recuento", "")
			}
			if _, err := tx.Exec(ctx, `INSERT INTO lab.isolates (result_id, position, organism, count) VALUES ($1, $2, $3, $4)`,
				resultID, i+1, org, count); err != nil {
				return err
			}
			seen := map[string]bool{}
			for _, sv := range iso.Susceptibilities {
				code := strings.ToUpper(strings.TrimSpace(sv.Antibiotic))
				interp := strings.ToUpper(strings.TrimSpace(sv.Interpretation))
				if seen[code] {
					return bad("Antibiótico repetido en el antibiograma", code)
				}
				seen[code] = true
				if interp != "S" && interp != "I" && interp != "R" {
					return bad("La interpretación es S, I o R", code)
				}
				if sv.MIC != nil && (*sv.MIC <= 0 || *sv.MIC >= 1e6) {
					return bad("CIM inválida", code)
				}
				var known bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM reference.antibiotics WHERE code = $1)`, code).Scan(&known); err != nil {
					return err
				}
				if !known {
					return bad("Antibiótico desconocido", code)
				}
				if _, err := tx.Exec(ctx, `INSERT INTO lab.susceptibilities (result_id, position, antibiotic, mic, interpretation)
					VALUES ($1, $2, $3, $4, $5)`, resultID, i+1, code, sv.MIC, interp); err != nil {
					return err
				}
			}
		}
	case "pathology":
		if len(in.Isolates) > 0 {
			return bad("Una patología no lleva aislamientos", "")
		}
		n := in.Narrative
		if n == nil {
			return bad("Escribe la descripción macroscópica, la microscópica y el diagnóstico", "")
		}
		for _, sec := range []struct{ name, body string }{{"macroscopic", n.Macroscopic}, {"microscopic", n.Microscopic}, {"diagnosis", n.Diagnosis}} {
			body := strings.TrimSpace(sec.body)
			if !textBetween(body, 3, 4000) {
				return bad("Escribe la descripción macroscópica, la microscópica y el diagnóstico", "")
			}
			if _, err := tx.Exec(ctx, `INSERT INTO lab.narratives (result_id, section, body) VALUES ($1, $2, $3)`, resultID, sec.name, body); err != nil {
				return err
			}
		}
	default:
		if len(in.Isolates) > 0 || in.Narrative != nil {
			return bad("Este examen se reporta con sus parámetros", "")
		}
	}
	return nil
}

// loadReports agrega aislamientos y descripciones a los resultados.
func loadReports(ctx context.Context, q querier, by map[string]*Result, ids []string) error {
	rows, err := q.Query(ctx, `SELECT result_id, position, organism, count FROM lab.isolates WHERE result_id = ANY($1::uuid[]) ORDER BY position`, ids)
	if err != nil {
		return err
	}
	type key struct {
		id  string
		pos int
	}
	iso := map[key]int{}
	for rows.Next() {
		var rid string
		var x Isolate
		if err := rows.Scan(&rid, &x.Position, &x.Organism, &x.Count); err != nil {
			rows.Close()
			return err
		}
		x.Susceptibilities = []Susceptibility{}
		by[rid].Isolates = append(by[rid].Isolates, x)
		iso[key{rid, x.Position}] = len(by[rid].Isolates) - 1
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = q.Query(ctx, `SELECT s.result_id, s.position, s.antibiotic, a.name, s.mic, s.interpretation
		FROM lab.susceptibilities s JOIN reference.antibiotics a ON a.code = s.antibiotic
		WHERE s.result_id = ANY($1::uuid[]) ORDER BY a.name`, ids)
	if err != nil {
		return err
	}
	for rows.Next() {
		var rid string
		var pos int
		var x Susceptibility
		if err := rows.Scan(&rid, &pos, &x.Antibiotic, &x.Name, &x.MIC, &x.Interpretation); err != nil {
			rows.Close()
			return err
		}
		i := iso[key{rid, pos}]
		by[rid].Isolates[i].Susceptibilities = append(by[rid].Isolates[i].Susceptibilities, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = q.Query(ctx, `SELECT result_id, section, body FROM lab.narratives WHERE result_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var rid, section, body string
		if err := rows.Scan(&rid, &section, &body); err != nil {
			return err
		}
		r := by[rid]
		if r.Narrative == nil {
			r.Narrative = &Narrative{}
		}
		switch section {
		case "macroscopic":
			r.Narrative.Macroscopic = body
		case "microscopic":
			r.Narrative.Microscopic = body
		case "diagnosis":
			r.Narrative.Diagnosis = body
		}
	}
	return rows.Err()
}
