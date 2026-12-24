package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
)

// Sealer cifra secretos en reposo (AES-256-GCM). El AAD ata cada cifrado a su
// registro: copiar el secreto TOTP de un usuario a otro no sirve.
type Sealer struct{ aead cipher.AEAD }

// NewSealer recibe la clave en base64 (32 bytes, variable MFA_KEY). Vacía solo
// en desarrollo: se deriva una clave fija de desarrollo para que los secretos
// sobrevivan a los reinicios locales. La configuración la prohíbe en producción.
func NewSealer(b64 string) (*Sealer, bool, error) {
	var key []byte
	dev := b64 == ""
	if dev {
		sum := sha256.Sum256([]byte("galeno: clave de desarrollo, nunca en producción"))
		key = sum[:]
	} else {
		k, err := base64.StdEncoding.DecodeString(b64)
		if err != nil || len(k) != 32 {
			return nil, false, errors.New("MFA_KEY debe ser 32 bytes en base64 (openssl rand -base64 32)")
		}
		key = k
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, false, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, false, err
	}
	return &Sealer{aead}, dev, nil
}

func (s *Sealer) Seal(plain []byte, aad string) []byte {
	nonce := make([]byte, s.aead.NonceSize())
	_, _ = rand.Read(nonce)
	return s.aead.Seal(nonce, nonce, plain, []byte(aad))
}

func (s *Sealer) Open(sealed []byte, aad string) ([]byte, error) {
	n := s.aead.NonceSize()
	if len(sealed) < n {
		return nil, errors.New("secreto cifrado inválido")
	}
	out, err := s.aead.Open(nil, sealed[:n], sealed[n:], []byte(aad))
	if err != nil {
		return nil, fmt.Errorf("no se pudo descifrar el secreto: %w", err)
	}
	return out, nil
}
