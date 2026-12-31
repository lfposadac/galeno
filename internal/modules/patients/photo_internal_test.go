package patients

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// landscape es una imagen 600 × 400: la mitad izquierda roja y la derecha azul.
func landscape() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 600, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 600; x++ {
			c := color.RGBA{220, 30, 30, 255}
			if x >= 300 {
				c = color.RGBA{30, 30, 220, 255}
			}
			img.Set(x, y, c)
		}
	}
	return img
}

// withExif mete un bloque APP1 EXIF con la orientación dada y un texto que
// hace de dato sensible (como lo serían el GPS o el modelo del teléfono).
func withExif(t *testing.T, jpg []byte, orientation uint16) []byte {
	t.Helper()
	var tiff bytes.Buffer
	tiff.WriteString("MM")
	_ = binary.Write(&tiff, binary.BigEndian, uint16(42))
	_ = binary.Write(&tiff, binary.BigEndian, uint32(8))
	_ = binary.Write(&tiff, binary.BigEndian, uint16(1)) // una entrada
	_ = binary.Write(&tiff, binary.BigEndian, uint16(0x0112))
	_ = binary.Write(&tiff, binary.BigEndian, uint16(3)) // SHORT
	_ = binary.Write(&tiff, binary.BigEndian, uint32(1))
	_ = binary.Write(&tiff, binary.BigEndian, orientation)
	_ = binary.Write(&tiff, binary.BigEndian, uint16(0))
	_ = binary.Write(&tiff, binary.BigEndian, uint32(0))
	tiff.WriteString("GPS-SECRETO-6.2442,-75.5812")
	payload := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(payload)+2))
	out := append([]byte{}, jpg[:2]...)
	out = append(out, seg...)
	out = append(out, payload...)
	return append(out, jpg[2:]...)
}

func encodeJPEG(t *testing.T, img image.Image) []byte {
	var b bytes.Buffer
	require.NoError(t, jpeg.Encode(&b, img, &jpeg.Options{Quality: 90}))
	return b.Bytes()
}

func TestPhotoIsReencodedRotatedAndStripped(t *testing.T) {
	src := withExif(t, encodeJPEG(t, landscape()), 6) // 6: girar 90° a la derecha
	require.Equal(t, 6, exifOrientation(src))
	require.Contains(t, string(src), "GPS-SECRETO")

	out, w, h, err := normalizePhoto(src)
	require.NoError(t, err)
	assert.Equal(t, [2]int{320, 480}, [2]int{w, h}, "girada queda vertical, y reducida a 480 px")
	cfg, format, err := image.DecodeConfig(bytes.NewReader(out))
	require.NoError(t, err)
	assert.Equal(t, "jpeg", format)
	assert.Equal(t, 320, cfg.Width, "máximo 480 px por lado, conservando la proporción")
	assert.Equal(t, 480, cfg.Height)
	assert.NotContains(t, string(out), "Exif", "sin metadatos")
	assert.NotContains(t, string(out), "GPS-SECRETO")
	assert.Equal(t, 1, exifOrientation(out))

	// Girada a la derecha, el rojo (izquierda) queda arriba.
	img, _, err := image.Decode(bytes.NewReader(out))
	require.NoError(t, err)
	r, _, b, _ := img.At(160, 40).RGBA()
	assert.Greater(t, r, b, "arriba debe quedar el rojo")
	r, _, b, _ = img.At(160, 440).RGBA()
	assert.Greater(t, b, r, "abajo debe quedar el azul")
}

func TestPhotoKeepsSmallImagesAndAcceptsPNG(t *testing.T) {
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 200, 100))))
	out, w, h, err := normalizePhoto(b.Bytes())
	require.NoError(t, err)
	assert.Equal(t, [2]int{200, 100}, [2]int{w, h}, "las pequeñas no se agrandan")
	assert.Equal(t, []byte{0xFF, 0xD8}, out[:2], "siempre sale JPEG")
}

func TestPhotoRejectsWhatIsNotAPhoto(t *testing.T) {
	cases := map[string][]byte{
		"texto":            []byte("<svg onload=alert(1)>"),
		"GIF":              []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"),
		"muy pequeña":      encodeJPEG(t, image.NewRGBA(image.Rect(0, 0, 20, 20))),
		"bomba de píxeles": pngHeader(50000, 50000),
		"JPEG truncado":    encodeJPEG(t, landscape())[:400],
	}
	for name, data := range cases {
		_, _, _, err := normalizePhoto(data)
		assert.Error(t, err, name)
	}
}

// pngHeader es un PNG que solo trae la cabecera, declarando un tamaño enorme:
// se debe rechazar sin intentar decodificarlo.
func pngHeader(w, h uint32) []byte {
	var ihdr bytes.Buffer
	_ = binary.Write(&ihdr, binary.BigEndian, w)
	_ = binary.Write(&ihdr, binary.BigEndian, h)
	ihdr.Write([]byte{8, 6, 0, 0, 0})
	chunk := append([]byte("IHDR"), ihdr.Bytes()...)
	var out bytes.Buffer
	out.WriteString("\x89PNG\r\n\x1a\n")
	_ = binary.Write(&out, binary.BigEndian, uint32(ihdr.Len()))
	out.Write(chunk)
	_ = binary.Write(&out, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	return out.Bytes()
}

func TestExifParserSurvivesGarbage(t *testing.T) {
	for _, data := range [][]byte{nil, {0xFF, 0xD8}, {0xFF, 0xD8, 0xFF, 0xE1, 0xFF, 0xFF}, append([]byte{0xFF, 0xD8, 0xFF, 0xE1, 0, 20}, []byte("Exif\x00\x00MM\x00\x2a\xff\xff\xff\xff")...)} {
		assert.Equal(t, 1, exifOrientation(data))
	}
}
