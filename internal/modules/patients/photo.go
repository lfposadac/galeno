package patients

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"image"
	"image/jpeg"
	_ "image/png" // decodifica PNG además de JPEG
	"io"
	"net/http"

	"github.com/jackc/pgx/v5"
	"golang.org/x/image/draw"

	"github.com/lfposadac/galeno/internal/platform/httpx"
)

const (
	// MaxPhotoUpload es lo más que se lee de una subida.
	MaxPhotoUpload = 5 << 20
	// Una imagen de más píxeles se rechaza antes de decodificarla: un PNG
	// pequeño puede declarar 50 000 × 50 000 y agotar la memoria.
	maxPhotoPixels = 40_000_000
	photoSide      = 480
)

var (
	errPhotoType  = httpx.Errf(http.StatusUnsupportedMediaType, "Formato de imagen no admitido", "Sube una foto JPEG o PNG")
	errPhotoBig   = httpx.Errf(http.StatusRequestEntityTooLarge, "La foto es muy pesada", "Máximo 5 MB")
	errPhotoSize  = httpx.Errf(http.StatusBadRequest, "Tamaño de imagen inválido", "Entre 64 y 8 000 px por lado")
	errNoPhoto    = httpx.Errf(http.StatusNotFound, "Sin foto", "")
	errNotPatient = httpx.Errf(http.StatusNotFound, "No encontrado", "")
	errNoConsent  = httpx.Errf(http.StatusConflict, "El paciente no ha autorizado la foto",
		"Registra primero su autorización para la foto: es un dato sensible y es opcional")
)

// SavePhoto valida la imagen, la re-codifica (sin metadatos, girada según
// EXIF, máximo 480 px por lado) y reemplaza la foto del paciente.
func (s *Service) SavePhoto(ctx context.Context, actor, patientID string, body io.Reader) error {
	data, err := io.ReadAll(io.LimitReader(body, MaxPhotoUpload+1))
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) || len(data) > MaxPhotoUpload {
		return errPhotoBig
	}
	if err != nil {
		return err
	}
	out, w, h, err := normalizePhoto(data)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(out)
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM patients.patients WHERE id = $1)`, patientID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return errNotPatient
		}
		var allowed bool
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT granted FROM patients.data_consents
			WHERE patient_id = $1 AND purpose = 'photo' ORDER BY recorded_at DESC, id DESC LIMIT 1), false)`, patientID).Scan(&allowed); err != nil {
			return err
		}
		if !allowed {
			return errNoConsent
		}
		if _, err := tx.Exec(ctx, `INSERT INTO patients.photos (patient_id, content, content_type, width, height, sha256, uploaded_at, uploaded_by)
			VALUES ($1, $2, 'image/jpeg', $3, $4, $5, $6, $7)
			ON CONFLICT (patient_id) DO UPDATE SET content = EXCLUDED.content, width = EXCLUDED.width, height = EXCLUDED.height,
				sha256 = EXCLUDED.sha256, uploaded_at = EXCLUDED.uploaded_at, uploaded_by = EXCLUDED.uploaded_by`,
			patientID, out, w, h, hex.EncodeToString(sum[:]), s.now(), actor); err != nil {
			return err
		}
		return record(ctx, tx, actor, "patients.photo_set", patientID)
	})
}

// Photo devuelve la foto (JPEG) y deja constancia de quién la miró.
func (s *Service) Photo(ctx context.Context, actor, patientID string) ([]byte, error) {
	var out []byte
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT content FROM patients.photos WHERE patient_id = $1`, patientID).Scan(&out)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoPhoto
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, actor, "patients.photo_read", patientID)
	})
	return out, err
}

// DeletePhoto quita la foto del paciente.
func (s *Service) DeletePhoto(ctx context.Context, actor, patientID string) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM patients.photos WHERE patient_id = $1`, patientID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errNoPhoto
		}
		return record(ctx, tx, actor, "patients.photo_delete", patientID)
	})
}

// normalizePhoto acepta JPEG o PNG y devuelve un JPEG nuevo: sin EXIF ni otros
// metadatos, con la orientación aplicada y reducido a máximo 480 px por lado.
func normalizePhoto(data []byte) (out []byte, w, h int, err error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png") {
		return nil, 0, 0, errPhotoType
	}
	if cfg.Width < 64 || cfg.Height < 64 || cfg.Width > 8000 || cfg.Height > 8000 || cfg.Width*cfg.Height > maxPhotoPixels {
		return nil, 0, 0, errPhotoSize
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, errPhotoType
	}
	if format == "jpeg" {
		img = orient(img, exifOrientation(data))
	}
	b := img.Bounds()
	w, h = b.Dx(), b.Dy()
	if w > photoSide || h > photoSide {
		if w >= h {
			w, h = photoSide, max(16, h*photoSide/w)
		} else {
			w, h = max(16, w*photoSide/h), photoSide
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 85}); err != nil {
		return nil, 0, 0, err
	}
	return buf.Bytes(), w, h, nil
}

// exifOrientation lee la etiqueta Orientation (0x0112) del bloque EXIF de un
// JPEG. Devuelve 1 (normal) si no está o el bloque no se entiende.
func exifOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	for i := 2; i+4 <= len(data); {
		if data[i] != 0xFF {
			return 1
		}
		marker := data[i+1]
		if marker == 0xDA || marker == 0xD9 { // empiezan los datos de la imagen
			return 1
		}
		size := int(binary.BigEndian.Uint16(data[i+2 : i+4]))
		if size < 2 || i+2+size > len(data) {
			return 1
		}
		seg := data[i+4 : i+2+size]
		if marker == 0xE1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			return tiffOrientation(seg[6:])
		}
		i += 2 + size
	}
	return 1
}

func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	ifd := int(bo.Uint32(t[4:8]))
	if ifd+2 > len(t) {
		return 1
	}
	n := int(bo.Uint16(t[ifd : ifd+2]))
	for k := 0; k < n; k++ {
		e := ifd + 2 + 12*k
		if e+12 > len(t) {
			return 1
		}
		if bo.Uint16(t[e:e+2]) == 0x0112 {
			if v := int(bo.Uint16(t[e+8 : e+10])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}

// orient aplica la orientación EXIF (1 a 8) a la imagen.
func orient(src image.Image, o int) image.Image {
	if o <= 1 || o > 8 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	ow, oh := w, h
	if o >= 5 {
		ow, oh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, ow, oh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var dx, dy int
			switch o {
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			dst.Set(dx, dy, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}
