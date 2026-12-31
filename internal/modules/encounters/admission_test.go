package encounters_test

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/modules/encounters"
	"github.com/lfposadac/galeno/internal/testkit"
)

func (w *world) siteCode(t *testing.T) string {
	t.Helper()
	var code string
	require.NoError(t, w.Pool.QueryRow(context.Background(), `SELECT code FROM platform.sites WHERE id = $1`, w.SiteID).Scan(&code))
	return code
}

func bogotaYear(t time.Time) int {
	loc, err := time.LoadLocation("America/Bogota")
	if err != nil {
		panic(err)
	}
	return t.In(loc).Year()
}

func TestAdmissionNumbersAreConsecutivePerSite(t *testing.T) {
	w := setup(t)
	prefix := fmt.Sprintf("%s-%d-", w.siteCode(t), bogotaYear(w.Clock.Now()))
	first := w.open(t, "outpatient")["admission_number"]
	second := w.open(t, "emergency")["admission_number"]
	assert.Equal(t, prefix+"000001", first)
	assert.Equal(t, prefix+"000002", second)

	code, out := w.Do(testkit.Request{Method: "POST", Path: "/v1/sites", Token: w.Admin,
		Body: map[string]string{"code": "SEDE-NORTE", "name": "Sede norte", "municipality_code": "05088"}})
	require.Equal(t, http.StatusCreated, code)
	north := out.(map[string]any)["id"].(string)
	tx, err := w.Pool.Begin(context.Background())
	require.NoError(t, err)
	defer tx.Rollback(context.Background()) //nolint:errcheck
	n, err := encounters.NextAdmission(context.Background(), tx, north, w.Clock.Now())
	require.NoError(t, err)
	assert.Equal(t, fmt.Sprintf("SEDE-NORTE-%d-000001", bogotaYear(w.Clock.Now())), n, "cada sede lleva su propio consecutivo")
}

func TestAdmissionYearIsBogotaTime(t *testing.T) {
	w := setup(t)
	ctx := context.Background()
	take := func(at time.Time) string {
		var n string
		require.NoError(t, pgx.BeginFunc(ctx, w.Pool, func(tx pgx.Tx) error {
			var err error
			n, err = encounters.NextAdmission(ctx, tx, w.SiteID, at)
			return err
		}))
		return n
	}
	code := w.siteCode(t)
	// 1 de enero a las 03:00 UTC todavía es 31 de diciembre en Bogotá.
	assert.Equal(t, code+"-2030-000001", take(time.Date(2031, 1, 1, 3, 0, 0, 0, time.UTC)))
	assert.Equal(t, code+"-2030-000002", take(time.Date(2031, 1, 1, 4, 59, 0, 0, time.UTC)))
	assert.Equal(t, code+"-2031-000001", take(time.Date(2031, 1, 1, 5, 0, 0, 0, time.UTC)), "el año nuevo empieza en 000001")
}

func TestAdmissionNumbersHaveNoGapsOrDuplicatesUnderLoad(t *testing.T) {
	w := setup(t)
	ctx := context.Background()
	const n = 20
	var (
		wg  sync.WaitGroup
		mu  sync.Mutex
		got []string
	)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = pgx.BeginFunc(ctx, w.Pool, func(tx pgx.Tx) error {
				num, err := encounters.NextAdmission(ctx, tx, w.SiteID, w.Clock.Now())
				if err != nil {
					return err
				}
				if i%4 == 0 {
					return fmt.Errorf("la admisión falla y su número no se gasta")
				}
				mu.Lock()
				got = append(got, num)
				mu.Unlock()
				return nil
			})
		}()
	}
	wg.Wait()
	sort.Strings(got)
	prefix := fmt.Sprintf("%s-%d-", w.siteCode(t), bogotaYear(w.Clock.Now()))
	want := make([]string, 0, len(got))
	for i := range got {
		want = append(want, fmt.Sprintf("%s%06d", prefix, i+1))
	}
	assert.Equal(t, want, got, "15 admisiones que sí se crearon: del 1 al 15, sin saltos ni repetidos")
}

func TestFindingAnEncounterByItsWristband(t *testing.T) {
	w := setup(t)
	enc := w.open(t, "emergency")
	number := enc["admission_number"].(string)
	find := func(token, site, num string) (int, any) {
		return w.Do(testkit.Request{Method: "GET", Path: "/v1/admissions/" + num, Token: token, Site: site})
	}

	code, out := find(w.doctor, w.SiteID, number)
	require.Equal(t, http.StatusOK, code, out)
	assert.Equal(t, enc["id"], out.(map[string]any)["id"])
	code, _ = find(w.adm, w.SiteID, number)
	assert.Equal(t, http.StatusOK, code, "admisiones la encuentra")

	code, _ = find(w.other, w.SiteID, number)
	assert.Equal(t, http.StatusNotFound, code, "otro médico sin relación de cuidado no la encuentra")
	code, _ = find(w.doctor, w.SiteID, "OTRA-2026-000001")
	assert.Equal(t, http.StatusNotFound, code)
	code, _ = find(w.doctor, w.SiteID, "1000000002")
	assert.Equal(t, http.StatusBadRequest, code, "el documento del paciente no sirve como número de ingreso")

	code, out = w.Do(testkit.Request{Method: "POST", Path: "/v1/sites", Token: w.Admin,
		Body: map[string]string{"code": "SEDE-SUR", "name": "Sede sur", "municipality_code": "05001"}})
	require.Equal(t, http.StatusCreated, code)
	south := out.(map[string]any)["id"].(string)
	admID := w.UserID("admisiones@clinica.example")
	code, _ = w.Do(testkit.Request{Method: "POST", Path: "/v1/users/" + admID + "/roles", Token: w.Admin, Body: map[string]string{"role": "admissions", "site_id": south}})
	require.Equal(t, http.StatusCreated, code)
	code, _ = find(w.adm, south, number)
	assert.Equal(t, http.StatusNotFound, code, "desde otra sede el número no existe")
}
