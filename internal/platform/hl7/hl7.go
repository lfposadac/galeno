// Package hl7 lee y escribe mensajes HL7 v2 (ER7: segmentos separados por
// retorno de carro, campos por |, componentes por ^, repeticiones por ~,
// subcomponentes por &, escape con \). Solo lo que usa la interfaz con el
// LIS: ORM^O01 de salida y ORU^R01 de entrada.
package hl7

import (
	"errors"
	"fmt"
	"strings"
)

const encoding = `^~\&`

var escaper = strings.NewReplacer(`\`, `\E\`, `|`, `\F\`, `^`, `\S\`, `&`, `\T\`, `~`, `\R\`, "\r", `\X0D\`, "\n", `\X0A\`)
var unescaper = strings.NewReplacer(`\E\`, `\`, `\F\`, `|`, `\S\`, `^`, `\T\`, `&`, `\R\`, `~`, `\X0D\`, "\r", `\X0A\`, "\n", `\.br\`, "\n")

// Escape protege un valor para ponerlo en un campo o componente.
func Escape(s string) string { return escaper.Replace(s) }

// Unescape devuelve el valor original de un componente.
func Unescape(s string) string { return unescaper.Replace(s) }

// Segment es un segmento: Fields[0] es el nombre (MSH, PID, OBX…). En MSH,
// Fields[1] es el separador de campos, como en la numeración del estándar.
type Segment struct {
	Fields []string
}

func (s Segment) Name() string { return s.Fields[0] }

// Field devuelve el campo n (1 = el primero después del nombre), sin
// desescapar, o "".
func (s Segment) Field(n int) string {
	if n < len(s.Fields) {
		return s.Fields[n]
	}
	return ""
}

// Component devuelve el componente c (desde 1) del campo n, desescapado.
func (s Segment) Component(n, c int) string {
	parts := strings.Split(strings.SplitN(s.Field(n), "~", 2)[0], "^")
	if c-1 < len(parts) {
		return Unescape(parts[c-1])
	}
	return ""
}

// Message es un mensaje leído.
type Message struct {
	Segments []Segment
}

// All devuelve los segmentos con ese nombre.
func (m Message) All(name string) []Segment {
	var out []Segment
	for _, s := range m.Segments {
		if s.Name() == name {
			out = append(out, s)
		}
	}
	return out
}

// Type devuelve MSH-9 como "ORU^R01".
func (m Message) Type() string {
	return m.Segments[0].Component(9, 1) + "^" + m.Segments[0].Component(9, 2)
}

// ControlID devuelve MSH-10.
func (m Message) ControlID() string { return m.Segments[0].Component(10, 1) }

const maxSize = 256 << 10

var ErrInvalid = errors.New("mensaje HL7 inválido")

// Parse lee un mensaje. Acepta segmentos separados por \r, \n o \r\n; exige
// MSH al comienzo con los separadores estándar.
func Parse(raw string) (Message, error) {
	if len(raw) > maxSize {
		return Message{}, fmt.Errorf("%w: supera %d KB", ErrInvalid, maxSize>>10)
	}
	raw = strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\r"), "\n", "\r")
	var m Message
	for _, line := range strings.Split(raw, "\r") {
		line = strings.TrimRight(line, " ")
		if line == "" {
			continue
		}
		if len(line) < 3 {
			return Message{}, fmt.Errorf("%w: segmento %q", ErrInvalid, line)
		}
		if len(m.Segments) == 0 {
			if !strings.HasPrefix(line, "MSH|"+encoding+"|") {
				return Message{}, fmt.Errorf("%w: debe empezar por MSH|%s|", ErrInvalid, encoding)
			}
			rest := strings.Split(line[4:], "|")
			m.Segments = append(m.Segments, Segment{Fields: append([]string{"MSH", "|"}, rest...)})
			continue
		}
		f := strings.Split(line, "|")
		if len(f[0]) != 3 || strings.ToUpper(f[0]) != f[0] {
			return Message{}, fmt.Errorf("%w: segmento %q", ErrInvalid, f[0])
		}
		m.Segments = append(m.Segments, Segment{Fields: f})
	}
	if len(m.Segments) == 0 {
		return Message{}, fmt.Errorf("%w: vacío", ErrInvalid)
	}
	return m, nil
}

// Builder arma un mensaje. Los valores se escapan; los componentes se pasan
// como []string.
type Builder struct {
	lines []string
}

// Add agrega un segmento. Cada campo es un string (un valor) o un []string
// (componentes).
func (b *Builder) Add(name string, fields ...any) *Builder {
	parts := []string{name}
	if name == "MSH" {
		parts = []string{"MSH", encoding}
	}
	for _, f := range fields {
		switch v := f.(type) {
		case string:
			parts = append(parts, Escape(v))
		case []string:
			c := make([]string, len(v))
			for i := range v {
				c[i] = Escape(v[i])
			}
			parts = append(parts, strings.TrimRight(strings.Join(c, "^"), "^"))
		default:
			panic(fmt.Sprintf("hl7: campo de tipo %T", f))
		}
	}
	b.lines = append(b.lines, strings.TrimRight(strings.Join(parts, "|"), "|"))
	return b
}

// String devuelve el mensaje con segmentos terminados en \r.
func (b *Builder) String() string { return strings.Join(b.lines, "\r") + "\r" }
