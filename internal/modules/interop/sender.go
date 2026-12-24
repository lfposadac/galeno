package interop

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/lfposadac/galeno/internal/platform/outbox"
)

// Sender entrega un documento a su destino.
type Sender interface {
	Destination() string
	Send(ctx context.Context, body []byte) error
}

// HTTPSender publica el Bundle en un servidor FHIR (POST {base}/Bundle).
type HTTPSender struct {
	Base   string
	Token  string // se envía como Bearer; nunca se registra
	Client *http.Client
}

func NewHTTPSender(base, token string) *HTTPSender {
	return &HTTPSender{Base: base, Token: token, Client: &http.Client{Timeout: 30 * time.Second}}
}

func (h *HTTPSender) Destination() string { return h.Base }

// Send devuelve outbox.ErrPermanent ante un rechazo del destinatario (4xx que
// no sea 408 ni 429): reintentar no lo arregla. Lo demás se reintenta.
func (h *HTTPSender) Send(ctx context.Context, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.Base+"/Bundle", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("%w: %v", outbox.ErrPermanent, err)
	}
	req.Header.Set("Content-Type", "application/fhir+json")
	req.Header.Set("Accept", "application/fhir+json")
	if h.Token != "" {
		req.Header.Set("Authorization", "Bearer "+h.Token)
	}
	res, err := h.Client.Do(req)
	if err != nil {
		return fmt.Errorf("envío del RDA: %w", err)
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<20))
	switch {
	case res.StatusCode >= 200 && res.StatusCode < 300:
		return nil
	case res.StatusCode == http.StatusRequestTimeout || res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500:
		return fmt.Errorf("el destino respondió %d", res.StatusCode)
	default:
		// Solo el estado: la respuesta puede repetir datos del documento.
		return fmt.Errorf("%w: el destino rechazó el documento (%d)", outbox.ErrPermanent, res.StatusCode)
	}
}
