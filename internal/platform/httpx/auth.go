package httpx

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// Route es una ruta de la API. El servidor junta las de todos los módulos y una
// prueba las compara con openapi.yaml.
type Route struct {
	Method, Path string
	Handler      http.HandlerFunc
}

// Principal es quien hace la petición, ya autenticado. SiteID es la sede en
// la que actúa (cabecera X-Site-ID) cuando la ruta trabaja por sede.
type Principal struct {
	UserID string
	SiteID string
}

type principalKey struct{}

// WithPrincipal guarda el usuario autenticado en el contexto.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// PrincipalFrom devuelve el usuario autenticado; ok es false en rutas públicas.
func PrincipalFrom(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok
}

// RateLimiter es una ventana fija por clave (normalmente la IP), en memoria.
// Frena la fuerza bruta en una instancia; con varias réplicas iría a Redis.
type RateLimiter struct {
	mu     sync.Mutex
	limit  int
	window time.Duration
	hits   map[string]*bucket
	now    func() time.Time
}

type bucket struct {
	count int
	reset time.Time
}

func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	return &RateLimiter{limit: limit, window: window, hits: map[string]*bucket{}, now: time.Now}
}

func (l *RateLimiter) allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.hits) > 10_000 {
		for k, b := range l.hits {
			if now.After(b.reset) {
				delete(l.hits, k)
			}
		}
	}
	b := l.hits[key]
	if b == nil || now.After(b.reset) {
		b = &bucket{reset: now.Add(l.window)}
		l.hits[key] = b
	}
	b.count++
	return b.count <= l.limit, b.reset.Sub(now)
}

// Wrap limita por IP de la conexión. Detrás de un proxy de confianza se
// configuraría su cabecera; X-Forwarded-For de cualquiera no se cree.
func (l *RateLimiter) Wrap(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			ip = r.RemoteAddr
		}
		if ok, retry := l.allow(ip); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
			WriteProblem(w, r, http.StatusTooManyRequests, "Demasiados intentos", "Espera un momento antes de intentar de nuevo")
			return
		}
		next(w, r)
	}
}
