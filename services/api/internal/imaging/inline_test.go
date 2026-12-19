package imaging

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const cameraLocation = "GPSLatitude 19.4326 N GPSLongitude 99.1332 W"

// jpegSegment arma un segmento JPEG (marcador y largo) con payload.
func jpegSegment(marker byte, payload []byte) []byte {
	segment := []byte{0xff, marker, 0, 0}
	binary.BigEndian.PutUint16(segment[2:], uint16(len(payload)+2)) //nolint:gosec // Payload corto del test.

	return append(segment, payload...)
}

// withJPEGMetadata mete EXIF con la ubicación, XMP e ICC justo después del
// SOI, como los escribe una cámara.
func withJPEGMetadata(t *testing.T, data []byte) []byte {
	t.Helper()
	require.Equal(t, []byte{0xff, 0xd8}, data[:2])

	var out bytes.Buffer
	out.Write(data[:2])
	out.Write(jpegSegment(0xe1, append([]byte("Exif\x00\x00"), cameraLocation...)))
	out.Write(jpegSegment(0xe1, []byte("http://ns.adobe.com/xap/1.0/\x00<x:xmpmeta>Author Example, "+cameraLocation+"</x:xmpmeta>")))
	out.Write(jpegSegment(0xe2, []byte("ICC_PROFILE\x00\x01\x01fake profile")))
	out.Write(data[2:])

	return out.Bytes()
}

// pngChunk arma un fragmento PNG con su CRC.
func pngChunk(kind string, payload []byte) []byte {
	chunk := make([]byte, 4, 12+len(payload))
	binary.BigEndian.PutUint32(chunk, uint32(len(payload))) //nolint:gosec // Payload corto del test.
	chunk = append(chunk, kind...)
	chunk = append(chunk, payload...)

	return binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(append([]byte(kind), payload...)))
}

// pngIHDREnd es donde termina el IHDR: firma (8) + largo, tipo, 13 bytes y CRC.
const pngIHDREnd = 8 + 4 + 4 + 13 + 4

// withPNGMetadata mete fragmentos de texto y EXIF después del IHDR.
func withPNGMetadata(t *testing.T, data []byte) []byte {
	t.Helper()

	var out bytes.Buffer
	out.Write(data[:pngIHDREnd])
	out.Write(pngChunk("tEXt", []byte("Comment\x00"+cameraLocation)))
	out.Write(pngChunk("iTXt", []byte("XML:com.adobe.xmp\x00\x00\x00\x00\x00"+cameraLocation)))
	out.Write(pngChunk("zTXt", []byte("Author\x00\x00x\x9c\x03\x00\x00\x00\x00\x01")))
	out.Write(pngChunk("eXIf", []byte("MM\x00*"+cameraLocation)))
	out.Write(data[pngIHDREnd:])

	return out.Bytes()
}

// pngClaiming cambia el ancho y el alto que declara el IHDR de un PNG válido,
// sin tocar sus datos: DecodeConfig lo cree, Decode no llegaría a leerlo.
func pngClaiming(t *testing.T, width, height uint32) []byte {
	t.Helper()

	data := encodePNG(t, halves(2, 2))
	header := data[12 : 12+4+13]
	binary.BigEndian.PutUint32(header[4:], width)
	binary.BigEndian.PutUint32(header[8:], height)
	binary.BigEndian.PutUint32(data[12+4+13:], crc32.ChecksumIEEE(header))

	return data
}

func pngChunkTypes(t *testing.T, data []byte) []string {
	t.Helper()

	var kinds []string
	for offset := 8; offset+8 <= len(data); {
		length := int(binary.BigEndian.Uint32(data[offset:]))
		kinds = append(kinds, string(data[offset+4:offset+8]))
		offset += 12 + length
	}

	return kinds
}

func TestReencodeInlineDropsJPEGMetadata(t *testing.T) {
	original := withJPEGMetadata(t, encodeJPEG(t, halves(64, 32)))
	require.Contains(t, string(original), cameraLocation, "the fixture carries the location")

	reencoded, err := ReencodeInline(original)

	require.NoError(t, err)
	assert.Equal(t, Format{"jpeg", "image/jpeg", "jpg"}, reencoded.Format)
	assert.Equal(t, 64, reencoded.Width)
	assert.Equal(t, 32, reencoded.Height)
	assert.NotContains(t, string(reencoded.Data), "GPS")
	assert.NotContains(t, string(reencoded.Data), "Exif")
	assert.NotContains(t, string(reencoded.Data), "xmpmeta")
	assert.NotContains(t, string(reencoded.Data), "ICC_PROFILE")
	assert.NotContains(t, string(reencoded.Data), []byte{0xff, 0xe1}, "no APP1 segment")

	decoded, name, err := image.Decode(bytes.NewReader(reencoded.Data))
	require.NoError(t, err)
	assert.Equal(t, "jpeg", name)
	assert.Equal(t, image.Rect(0, 0, 64, 32), decoded.Bounds())
}

func TestReencodeInlineDropsPNGMetadataWithoutLosingPixels(t *testing.T) {
	source := halves(40, 20)
	original := withPNGMetadata(t, encodePNG(t, source))
	require.Contains(t, pngChunkTypes(t, original), "tEXt")

	reencoded, err := ReencodeInline(original)

	require.NoError(t, err)
	assert.Equal(t, Format{"png", "image/png", "png"}, reencoded.Format)
	assert.Equal(t, []string{"IHDR", "IDAT", "IEND"}, pngChunkTypes(t, reencoded.Data))
	assert.NotContains(t, string(reencoded.Data), "GPS")

	decoded, err := png.Decode(bytes.NewReader(reencoded.Data))
	require.NoError(t, err)
	for _, point := range []image.Point{{0, 0}, {19, 10}, {20, 10}, {39, 19}} {
		want := color.RGBAModel.Convert(source.At(point.X, point.Y))
		assert.Equal(t, want, color.RGBAModel.Convert(decoded.At(point.X, point.Y)), "PNG is lossless at %v", point)
	}
}

func TestReencodeInlineAcceptsSmallImages(t *testing.T) {
	reencoded, err := ReencodeInline(encodePNG(t, halves(1, 1)))

	require.NoError(t, err)
	assert.Equal(t, 1, reencoded.Width)
	assert.Equal(t, 1, reencoded.Height)
}

func TestReencodeInlineAcceptsTheMaximumSide(t *testing.T) {
	reencoded, err := ReencodeInline(encodePNG(t, image.NewGray(image.Rect(0, 0, maxSide, 1))))

	require.NoError(t, err)
	assert.Equal(t, maxSide, reencoded.Width)
}

func TestReencodeInlineIsDeterministic(t *testing.T) {
	original := encodeJPEG(t, halves(16, 16))

	first, err := ReencodeInline(original)
	require.NoError(t, err)
	second, err := ReencodeInline(original)
	require.NoError(t, err)

	assert.Equal(t, first.Data, second.Data, "the same upload gives the same key")
}

func TestReencodeInlineRejects(t *testing.T) {
	gif := []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;")
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`)
	truncated := encodePNG(t, halves(8, 8))
	truncated = truncated[:len(truncated)-20]

	tests := map[string][]byte{
		"empty":                    nil,
		"more than 2 MiB":          append(encodePNG(t, halves(2, 2)), make([]byte, MaxBytes)...),
		"webp":                     readFixture(t, "cover-lossy.webp"),
		"gif":                      gif,
		"svg":                      svg,
		"text":                     []byte("hello"),
		"png signature, bad data":  append([]byte("\x89PNG\r\n\x1a\n"), "garbage"...),
		"jpeg signature, bad data": append([]byte{0xff, 0xd8, 0xff}, "garbage"...),
		"truncated png":            truncated,
		"wider than 4096":          encodePNG(t, image.NewGray(image.Rect(0, 0, maxSide+1, 1))),
		"taller than 4096":         encodePNG(t, image.NewGray(image.Rect(0, 0, 1, maxSide+1))),
		"claims 100000 × 100000":   pngClaiming(t, 100_000, 100_000),
		"claims zero width":        pngClaiming(t, 0, 10),
	}

	for name, data := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := ReencodeInline(data)

			require.ErrorIs(t, err, ErrInvalidImage)
		})
	}
}
