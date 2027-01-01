// Galeno: sistema de información hospitalaria. Sin argumentos sirve la API.
// Subcomandos (leen la contraseña de la entrada estándar):
//
//	galeno bootstrap   prepara una instalación vacía: institución, sede y primera cuenta de administración
//	galeno create-user crea una cuenta del personal sin roles
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lfposadac/galeno"
	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/modules/accidents"
	"github.com/lfposadac/galeno/internal/modules/billing"
	"github.com/lfposadac/galeno/internal/modules/contracts"
	"github.com/lfposadac/galeno/internal/modules/coverage"
	"github.com/lfposadac/galeno/internal/modules/encounters"
	"github.com/lfposadac/galeno/internal/modules/identity"
	"github.com/lfposadac/galeno/internal/modules/imaging"
	"github.com/lfposadac/galeno/internal/modules/inpatient"
	"github.com/lfposadac/galeno/internal/modules/interop"
	"github.com/lfposadac/galeno/internal/modules/inventory"
	"github.com/lfposadac/galeno/internal/modules/lab"
	"github.com/lfposadac/galeno/internal/modules/patients"
	"github.com/lfposadac/galeno/internal/modules/pharmacy"
	"github.com/lfposadac/galeno/internal/modules/purchasing"
	"github.com/lfposadac/galeno/internal/modules/records"
	"github.com/lfposadac/galeno/internal/modules/scheduling"
	"github.com/lfposadac/galeno/internal/modules/surgery"
	"github.com/lfposadac/galeno/internal/modules/traceability"
	"github.com/lfposadac/galeno/internal/platform/config"
	"github.com/lfposadac/galeno/internal/platform/database"
	"github.com/lfposadac/galeno/internal/platform/outbox"
	"github.com/lfposadac/galeno/internal/platform/security"
	"github.com/lfposadac/galeno/internal/server"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	var err error
	switch {
	case len(os.Args) > 1 && os.Args[1] == "create-user":
		err = createUser(os.Args[2:])
	case len(os.Args) > 1 && os.Args[1] == "bootstrap":
		err = bootstrap(os.Args[2:])
	default:
		err = serve(log)
	}
	if err != nil {
		log.Error("galeno se detuvo", "err", err)
		os.Exit(1)
	}
}

// setup carga la configuración, abre la base, migra y arma la identidad.
func setup(ctx context.Context, log *slog.Logger) (config.Config, *pgxpool.Pool, *identity.Service, error) {
	cfg, err := config.Load()
	if err != nil {
		return cfg, nil, nil, err
	}
	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return cfg, nil, nil, err
	}
	if err := database.Migrate(ctx, pool); err != nil {
		pool.Close()
		return cfg, nil, nil, err
	}
	ids := identity.Defaults()
	jwt, generated, err := security.NewJWT(cfg.JWTPrivateKey, ids.AccessTTL)
	if err != nil {
		pool.Close()
		return cfg, nil, nil, err
	}
	sealer, devKey, err := security.NewSealer(cfg.MFAKey)
	if err != nil {
		pool.Close()
		return cfg, nil, nil, err
	}
	if generated {
		log.Warn("JWT_PRIVATE_KEY vacía: se generó una clave temporal (solo desarrollo)")
	}
	if devKey {
		log.Warn("MFA_KEY vacía: se usa la clave fija de desarrollo (nunca en producción)")
	}
	return cfg, pool, identity.NewService(pool, jwt, sealer, ids, nil), nil
}

func serve(log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cfg, pool, ids, err := setup(ctx, log)
	if err != nil {
		return err
	}
	defer pool.Close()

	mods, dispatch := modules(cfg, pool, ids, log)
	go dispatch.Run(ctx, cfg.OutboxInterval)
	srv := &http.Server{
		Addr: cfg.Addr,
		Handler: server.New(server.Deps{Log: log, DB: pool, Spec: galeno.Spec, CORSOrigins: cfg.CORSOrigins,
			Modules: mods}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}
	errc := make(chan error, 1)
	go func() {
		log.Info("escuchando", "addr", cfg.Addr, "production", cfg.Production)
		errc <- srv.ListenAndServe()
	}()
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	return srv.Shutdown(shutdown)
}

// modules arma los módulos de negocio en el orden en que se montan.
// modules arma los módulos y el despachador del outbox que envía a terceros.
func modules(cfg config.Config, pool *pgxpool.Pool, ids *identity.Service, log *slog.Logger) ([]server.Module, *outbox.Dispatcher) {
	id := identity.New(ids, log)
	accSvc := access.NewService(pool, ids, nil)
	acc := access.New(accSvc, id, log)
	patSvc := patients.NewService(pool, nil)
	pat := patients.New(patSvc, acc, log)
	covSvc := coverage.NewService(pool, patSvc, nil)
	cov := coverage.New(covSvc, acc, log)
	sch := scheduling.New(scheduling.NewService(pool, patSvc, accSvc, nil), acc, log)
	encSvc := encounters.NewService(pool, accSvc, patSvc, nil)
	enc := encounters.New(encSvc, acc, log)
	recSvc := records.NewService(pool, accSvc, encSvc, patSvc, nil)
	recSvc.UseCoverage(covSvc)
	rec := records.New(recSvc, acc, log)
	inp := inpatient.New(inpatient.NewService(pool, encSvc, patSvc, nil), acc, log)
	acd := accidents.New(accidents.NewService(pool, encSvc, patSvc, nil), acc, log)
	surSvc := surgery.NewService(pool, encSvc, patSvc, accSvc, nil)
	sur := surgery.New(surSvc, acc, log)
	inv := inventory.New(inventory.NewService(pool, nil), acc, log)
	phm := pharmacy.New(pharmacy.NewService(pool, recSvc, accSvc, nil), acc, log)
	buy := purchasing.New(purchasing.NewService(pool, nil), acc, log)
	trc := traceability.New(traceability.NewService(pool, patSvc, nil), acc, log)
	con := contracts.New(contracts.NewService(pool, covSvc, nil), acc, log)
	bil := billing.New(billing.NewService(pool, encSvc, covSvc, patSvc, surSvc, nil), acc, log)
	lbm := lab.New(lab.NewService(pool, recSvc, patSvc, encSvc, nil), acc, log)
	img := imaging.New(imaging.NewService(pool, recSvc, patSvc, encSvc, accSvc, cfg.ViewerURL, nil), acc, log)

	var sender interop.Sender
	if cfg.RDAEndpoint != "" {
		sender = interop.NewHTTPSender(cfg.RDAEndpoint, cfg.RDAToken)
	} else {
		log.Warn("RDA_ENDPOINT vacía: los RDA se arman y se guardan, pero no se envían")
	}
	dispatch := outbox.NewDispatcher(pool, log, nil)
	interop.NewService(pool, encSvc, patSvc, recSvc, accSvc, sender, nil).Register(dispatch)
	return []server.Module{id, acc, pat, cov, sch, enc, rec, inp, acd, sur, inv, phm, lbm, img, buy, trc, con, bil, interop.New(pool, acc, log)}, dispatch
}

func readPassword() (string, error) {
	fmt.Fprintln(os.Stderr, "Contraseña (12 a 128 caracteres), seguida de Enter:")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", errors.New("no se recibió la contraseña")
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// bootstrap: galeno bootstrap -institution "Clínica Demo" -nit 900123456 -dv 8 -kind private \
//
//	-site-code SEDE-1 -site-name "Sede principal" -municipality 05001 \
//	-email admin@clinica.example -name "Administración" < contraseña
func bootstrap(args []string) error {
	fs := flag.NewFlagSet("bootstrap", flag.ContinueOnError)
	inst := fs.String("institution", "", "nombre de la institución")
	nit := fs.String("nit", "", "NIT sin dígito de verificación")
	dv := fs.Int("dv", -1, "dígito de verificación del NIT")
	kind := fs.String("kind", "private", "private o ese")
	siteCode := fs.String("site-code", "", "código de la primera sede")
	siteName := fs.String("site-name", "", "nombre de la primera sede")
	muni := fs.String("municipality", "", "código DIVIPOLA del municipio de la sede")
	email := fs.String("email", "", "correo de la cuenta de administración")
	name := fs.String("name", "", "nombre de la cuenta de administración")
	if err := fs.Parse(args); err != nil {
		return err
	}
	pw, err := readPassword()
	if err != nil {
		return err
	}
	ctx := context.Background()
	_, pool, ids, err := setup(ctx, slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err != nil {
		return err
	}
	defer pool.Close()
	id, err := access.NewService(pool, ids, nil).Bootstrap(ctx,
		access.Institution{Name: *inst, NIT: *nit, NITDV: *dv, Kind: *kind},
		access.NewSite{Code: *siteCode, Name: *siteName, MunicipalityCode: *muni},
		identity.NewUser{Email: *email, FullName: *name, Password: pw})
	if err != nil {
		return err
	}
	fmt.Println(id)
	return nil
}

// createUser: galeno create-user -email ana@clinica.example -name "Ana Pérez" < contraseña
func createUser(args []string) error {
	fs := flag.NewFlagSet("create-user", flag.ContinueOnError)
	email := fs.String("email", "", "correo de la cuenta")
	name := fs.String("name", "", "nombre completo")
	if err := fs.Parse(args); err != nil {
		return err
	}
	pw, err := readPassword()
	if err != nil {
		return err
	}
	ctx := context.Background()
	_, pool, ids, err := setup(ctx, slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err != nil {
		return err
	}
	defer pool.Close()
	id, err := ids.CreateUser(ctx, identity.NewUser{Email: *email, FullName: *name, Password: pw}, "")
	if err != nil {
		return err
	}
	fmt.Println(id)
	return nil
}
