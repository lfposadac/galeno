package records

import (
	"context"
	"time"
)

// PrescriptionAt devuelve una fórmula con la sede donde se firmó, para que
// farmacia la dispense. No revisa la relación de cuidado: esa regla la pone
// farmacia (solo fórmulas de su sede) y deja la lectura en la bitácora.
func (s *Service) PrescriptionAt(ctx context.Context, id string) (Prescription, string, error) {
	var site string
	if err := s.db.QueryRow(ctx, `SELECT site_id FROM records.prescriptions WHERE id = $1`, id).Scan(&site); err != nil {
		return Prescription{}, "", err
	}
	list, err := s.prescriptions(ctx, `p.id = $1`, id)
	if err != nil || len(list) == 0 {
		return Prescription{}, "", err
	}
	return list[0], site, nil
}

// SitePrescriptions devuelve las fórmulas sin anular de una sede firmadas
// desde since y vigentes en la fecha today (AAAA-MM-DD): la cola de farmacia.
func (s *Service) SitePrescriptions(ctx context.Context, siteID string, since time.Time, today string) ([]Prescription, error) {
	return s.prescriptions(ctx, `p.site_id = $1 AND p.created_at >= $2 AND p.valid_until >= $3::date AND x.reason IS NULL`,
		siteID, since, today)
}

// OrderAt devuelve una orden con la sede donde se firmó, para que laboratorio
// la procese. Como PrescriptionAt, la regla de acceso la pone quien la usa.
func (s *Service) OrderAt(ctx context.Context, id string) (Order, string, error) {
	var site string
	if err := s.db.QueryRow(ctx, `SELECT site_id FROM records.orders WHERE id = $1`, id).Scan(&site); err != nil {
		return Order{}, "", err
	}
	list, err := s.orders(ctx, `o.id = $1`, id)
	if err != nil || len(list) == 0 {
		return Order{}, "", err
	}
	return list[0], site, nil
}

// SiteOrders devuelve las órdenes sin anular de una sede firmadas desde since
// con alguno de los códigos CUPS dados: la lista de trabajo del laboratorio.
func (s *Service) SiteOrders(ctx context.Context, siteID string, codes []string, since time.Time) ([]Order, error) {
	return s.orders(ctx, `o.site_id = $1 AND o.cups_code = ANY($2::text[]) AND o.created_at >= $3 AND x.reason IS NULL`, siteID, codes, since)
}
