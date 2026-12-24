// Package galeno expone el contrato OpenAPI para que el servidor lo publique y
// las pruebas lo comparen con las rutas reales.
package galeno

import _ "embed"

// Spec es el contrato de la API (openapi.yaml), escrito antes que el código.
//
//go:embed openapi.yaml
var Spec []byte
