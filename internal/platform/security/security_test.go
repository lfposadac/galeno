package security

import (
	"encoding/base32"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Vectores del apéndice B de la RFC 6238 (SHA-1), recortados a 6 dígitos.
func TestTOTPMatchesRFC6238Vectors(t *testing.T) {
	secret := []byte("12345678901234567890")
	cases := map[int64]string{
		59:          "287082",
		1111111109:  "081804",
		1111111111:  "050471",
		1234567890:  "005924",
		2000000000:  "279037",
		20000000000: "353130",
	}
	for unix, want := range cases {
		assert.Equal(t, want, TOTPCode(secret, TOTPStep(time.Unix(unix, 0))), "t=%d", unix)
	}
}

func TestVerifyTOTPAcceptsNeighbourStepsAndRejectsReplay(t *testing.T) {
	secret := NewTOTPSecret()
	now := time.Unix(1_800_000_000, 0)
	step := TOTPStep(now)

	got, ok := VerifyTOTP(secret, TOTPCode(secret, step-1), now, 0)
	assert.True(t, ok, "el paso anterior se acepta por desfase de reloj")
	assert.Equal(t, step-1, got)

	_, ok = VerifyTOTP(secret, TOTPCode(secret, step-2), now, 0)
	assert.False(t, ok, "dos pasos atrás ya no sirve")

	_, ok = VerifyTOTP(secret, TOTPCode(secret, step), now, step)
	assert.False(t, ok, "un código ya usado no sirve otra vez")

	_, ok = VerifyTOTP(secret, "12345", now, 0)
	assert.False(t, ok)
	_, ok = VerifyTOTP(NewTOTPSecret(), TOTPCode(secret, step), now, 0)
	assert.False(t, ok, "otro secreto, otro código")
}

func TestOTPAuthURI(t *testing.T) {
	secret := []byte("12345678901234567890") // secreto de prueba de la RFC 6238
	uri := OTPAuthURI("Galeno", "medico@clinica.example", secret)
	assert.True(t, strings.HasPrefix(uri, "otpauth://totp/Galeno:medico@clinica.example?"))
	assert.Contains(t, uri, "secret="+Base32Secret(secret))
	assert.Contains(t, uri, "issuer=Galeno")

	// Base32 sin relleno, que es lo que esperan las apps de autenticación.
	enc := Base32Secret(secret)
	assert.NotContains(t, enc, "=")
	back, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(enc)
	require.NoError(t, err)
	assert.Equal(t, secret, back)
}

func TestPasswords(t *testing.T) {
	h := DefaultArgon2id()
	hash, err := h.Hash("una contraseña larga de prueba")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(hash, "$argon2id$"))
	assert.True(t, h.Verify("una contraseña larga de prueba", hash))
	assert.False(t, h.Verify("otra contraseña", hash))
	assert.False(t, h.Verify("no-hay-cuenta", ""), "sin cuenta nunca verifica, ni con la contraseña del hash ficticio")
}

func TestSealerBindsSecretsToTheirOwner(t *testing.T) {
	s, dev, err := NewSealer("")
	require.NoError(t, err)
	assert.True(t, dev)
	sealed := s.Seal([]byte("secreto"), "usuario-a")
	plain, err := s.Open(sealed, "usuario-a")
	require.NoError(t, err)
	assert.Equal(t, "secreto", string(plain))
	_, err = s.Open(sealed, "usuario-b")
	assert.Error(t, err, "un secreto copiado a otro usuario no se descifra")

	again, _, _ := NewSealer("")
	plain, err = again.Open(sealed, "usuario-a")
	require.NoError(t, err, "la clave de desarrollo es estable entre reinicios")
	assert.Equal(t, "secreto", string(plain))

	_, _, err = NewSealer("corta")
	assert.Error(t, err)
}

func TestJWT(t *testing.T) {
	j, generated, err := NewJWT("", 15*time.Minute)
	require.NoError(t, err)
	assert.True(t, generated)
	now := time.Unix(1_800_000_000, 0)
	tok, exp, err := j.Issue("usuario-1", now)
	require.NoError(t, err)
	assert.Equal(t, now.Add(15*time.Minute), exp)

	sub, err := j.Verify(tok, now.Add(time.Minute))
	require.NoError(t, err)
	assert.Equal(t, "usuario-1", sub)

	_, err = j.Verify(tok, now.Add(16*time.Minute))
	assert.Error(t, err, "vencido")
	other, _, _ := NewJWT("", time.Minute)
	_, err = other.Verify(tok, now)
	assert.Error(t, err, "firmado con otra clave")
	_, err = j.Verify(tok[:len(tok)-2]+"xx", now)
	assert.Error(t, err, "alterado")
}
