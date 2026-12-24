package identity

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/lfposadac/galeno/internal/platform/httpx"
)

// Module expone la identidad por HTTP.
type Module struct {
	svc *Service
	log *slog.Logger
	// Límites por IP: credenciales (fuerza bruta) y renovación (más holgado).
	credLimit, refreshLimit *httpx.RateLimiter
}

// CredentialsPerIP es cuántas peticiones de entrada (contraseña, configuración
// y código del segundo factor) admite una IP cada 5 minutos. Un hospital suele
// salir a internet por una sola IP y en el cambio de turno entran decenas de
// personas, cada una con tres peticiones; la fuerza bruta contra una cuenta la
// frena además el bloqueo tras 5 intentos fallidos.
const CredentialsPerIP = 60

func New(svc *Service, log *slog.Logger) *Module {
	return &Module{svc: svc, log: log,
		credLimit: httpx.NewRateLimiter(CredentialsPerIP, 5*time.Minute), refreshLimit: httpx.NewRateLimiter(120, 5*time.Minute)}
}

func (m *Module) Routes() []httpx.Route {
	return []httpx.Route{
		{Method: "POST", Path: "/v1/auth/login", Handler: m.credLimit.Wrap(m.login)},
		{Method: "POST", Path: "/v1/auth/mfa/setup", Handler: m.credLimit.Wrap(m.setupMFA)},
		{Method: "POST", Path: "/v1/auth/mfa/verify", Handler: m.credLimit.Wrap(m.verifyMFA)},
		{Method: "POST", Path: "/v1/auth/refresh", Handler: m.refreshLimit.Wrap(m.refresh)},
		{Method: "POST", Path: "/v1/auth/logout", Handler: m.refreshLimit.Wrap(m.logout)},
		{Method: "GET", Path: "/v1/me", Handler: m.Authed(m.me)},
	}
}

// Authed exige un access token válido y deja al usuario en el contexto.
func (m *Module) Authed(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h := r.Header.Get("Authorization")
		token, ok := strings.CutPrefix(h, "Bearer ")
		if !ok || token == "" {
			w.Header().Set("WWW-Authenticate", `Bearer realm="galeno"`)
			httpx.WriteProblem(w, r, http.StatusUnauthorized, "No autenticado", "Falta el token de acceso")
			return
		}
		p, err := m.svc.Authenticate(r.Context(), token)
		if err != nil {
			w.Header().Set("WWW-Authenticate", `Bearer realm="galeno", error="invalid_token"`)
			httpx.Fail(w, r, m.log, err)
			return
		}
		next(w, r.WithContext(httpx.WithPrincipal(r.Context(), p)))
	}
}

func (m *Module) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	out, err := m.svc.Login(r.Context(), in.Email, in.Password)
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

type challengeIn struct {
	Challenge string `json:"challenge"`
	Code      string `json:"code"`
}

func (m *Module) setupMFA(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Challenge string `json:"challenge"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	out, err := m.svc.SetupMFA(r.Context(), in.Challenge)
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (m *Module) verifyMFA(w http.ResponseWriter, r *http.Request) {
	var in challengeIn
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	out, err := m.svc.VerifyMFA(r.Context(), in.Challenge, in.Code)
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

type refreshIn struct {
	RefreshToken string `json:"refresh_token"`
}

func (m *Module) refresh(w http.ResponseWriter, r *http.Request) {
	var in refreshIn
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	out, err := m.svc.Refresh(r.Context(), in.RefreshToken)
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (m *Module) logout(w http.ResponseWriter, r *http.Request) {
	var in refreshIn
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	if err := m.svc.Logout(r.Context(), in.RefreshToken); err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) me(w http.ResponseWriter, r *http.Request) {
	p, _ := httpx.PrincipalFrom(r.Context())
	u, err := m.svc.Me(r.Context(), p.UserID)
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, u)
}
