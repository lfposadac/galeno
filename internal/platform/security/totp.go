package security

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" // #nosec G505 -- RFC 6238 usa HMAC-SHA1; HMAC no depende de la resistencia a colisiones
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"time"
)

// TOTP (RFC 6238) con los parámetros que aceptan todas las apps de
// autenticación: HMAC-SHA1, 6 dígitos y pasos de 30 segundos.
const (
	totpStep   = 30
	totpDigits = 6
	// Se acepta el paso anterior y el siguiente por desfase de relojes.
	totpSkew = 1
)

// NewTOTPSecret crea un secreto de 20 bytes (160 bits, lo que recomienda la RFC 4226).
func NewTOTPSecret() []byte {
	b := make([]byte, 20)
	_, _ = rand.Read(b)
	return b
}

// TOTPStep es el número de paso de 30 segundos en el instante t.
func TOTPStep(t time.Time) int64 { return t.Unix() / totpStep }

// TOTPCode calcula el código de un paso.
func TOTPCode(secret []byte, step int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step)) // #nosec G115 -- el paso siempre es positivo
	mac := hmac.New(sha1.New, secret)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	bin := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", totpDigits, bin%1_000_000)
}

// VerifyTOTP compara en tiempo constante contra los pasos vecinos y devuelve
// el paso que coincidió. Un paso igual o anterior a lastStep se rechaza: el
// mismo código no sirve dos veces.
func VerifyTOTP(secret []byte, code string, now time.Time, lastStep int64) (int64, bool) {
	if len(code) != totpDigits {
		return 0, false
	}
	current := TOTPStep(now)
	matched := int64(-1)
	for s := current - totpSkew; s <= current+totpSkew; s++ {
		if subtle.ConstantTimeCompare([]byte(TOTPCode(secret, s)), []byte(code)) == 1 {
			matched = s
		}
	}
	if matched < 0 || matched <= lastStep {
		return 0, false
	}
	return matched, true
}

// OTPAuthURI es lo que muestra el código QR para la app de autenticación.
func OTPAuthURI(issuer, account string, secret []byte) string {
	enc := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(secret)
	label := url.PathEscape(issuer + ":" + account)
	q := url.Values{"secret": {enc}, "issuer": {issuer}, "algorithm": {"SHA1"}, "digits": {"6"}, "period": {"30"}}
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// Base32Secret es el secreto en el formato que se escribe a mano en la app.
func Base32Secret(secret []byte) string {
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(secret)
}
