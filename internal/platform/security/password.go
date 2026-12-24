// Package security reúne las primitivas criptográficas de Galeno: contraseñas
// (Argon2id), tokens de acceso (Ed25519), secretos cifrados en reposo
// (AES-256-GCM) y códigos de un solo uso (TOTP, RFC 6238).
package security

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Argon2id con los parámetros mínimos de OWASP (19 MiB, 2 pasadas, 1 hilo).
type Argon2id struct {
	Memory  uint32 // KiB
	Time    uint32
	Threads uint8
}

func DefaultArgon2id() Argon2id { return Argon2id{Memory: 19 * 1024, Time: 2, Threads: 1} }

const keyLen = 32

func (a Argon2id) Hash(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, a.Time, a.Memory, a.Threads, keyLen)
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, a.Memory, a.Time, a.Threads,
		b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// dummy es un hash fijo para gastar el mismo tiempo cuando no hay cuenta.
var dummy, _ = DefaultArgon2id().Hash("no-hay-cuenta")

func (a Argon2id) Verify(password, encoded string) bool {
	if encoded == "" {
		encoded = dummy
	}
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil || m > 256*1024 || t > 10 || p > 8 {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(want) != keyLen {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, t, m, p, keyLen)
	ok := subtle.ConstantTimeCompare(got, want) == 1
	return ok && encoded != dummy
}
