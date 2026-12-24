package security

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	issuer   = "galeno"
	audience = "galeno-api"
)

// JWT emite y verifica access tokens firmados con Ed25519 (EdDSA): la clave
// pública podría publicarse para que otros servicios verifiquen sin el secreto.
type JWT struct {
	priv ed25519.PrivateKey
	pub  ed25519.PublicKey
	ttl  time.Duration
}

// NewJWT recibe la semilla de 32 bytes en base64 (JWT_PRIVATE_KEY). Vacía en
// desarrollo: se genera una al vuelo y las sesiones no sobreviven reinicios.
func NewJWT(seedB64 string, ttl time.Duration) (*JWT, bool, error) {
	var seed []byte
	generated := seedB64 == ""
	if generated {
		seed = make([]byte, ed25519.SeedSize)
		if _, err := rand.Read(seed); err != nil {
			return nil, false, err
		}
	} else {
		var err error
		seed, err = base64.StdEncoding.DecodeString(seedB64)
		if err != nil || len(seed) != ed25519.SeedSize {
			return nil, false, errors.New("JWT_PRIVATE_KEY debe ser 32 bytes en base64 (openssl rand -base64 32)")
		}
	}
	priv := ed25519.NewKeyFromSeed(seed)
	return &JWT{priv: priv, pub: priv.Public().(ed25519.PublicKey), ttl: ttl}, generated, nil
}

func (j *JWT) Issue(userID string, now time.Time) (string, time.Time, error) {
	exp := now.Add(j.ttl)
	id := make([]byte, 12)
	if _, err := rand.Read(id); err != nil {
		return "", time.Time{}, err
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, jwt.RegisteredClaims{
		Subject: userID, Issuer: issuer, Audience: jwt.ClaimStrings{audience},
		IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(exp), ID: base64.RawURLEncoding.EncodeToString(id),
	})
	s, err := tok.SignedString(j.priv)
	return s, exp, err
}

// Verify acepta solo EdDSA, con emisor, audiencia y vencimiento obligatorios.
func (j *JWT) Verify(token string, now time.Time) (string, error) {
	claims := &jwt.RegisteredClaims{}
	_, err := jwt.ParseWithClaims(token, claims, func(*jwt.Token) (any, error) { return j.pub, nil },
		jwt.WithValidMethods([]string{"EdDSA"}), jwt.WithIssuer(issuer), jwt.WithAudience(audience),
		jwt.WithExpirationRequired(), jwt.WithTimeFunc(func() time.Time { return now }), jwt.WithLeeway(30*time.Second))
	if err != nil {
		return "", fmt.Errorf("token inválido: %w", err)
	}
	return claims.Subject, nil
}
