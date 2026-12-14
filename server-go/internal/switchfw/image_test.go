// image_test.go — validación de imágenes de switch (#2354).
package switchfw

import (
	"errors"
	"testing"
)

// crcAppend devuelve los dos bytes que, añadidos al final, dejan el CRC del
// fichero completo en 0xb001. Es el mismo cálculo que hace crc_calculator.
func crcAppend(data []byte) (byte, byte) {
	base := CRC16(data)
	for x := 0; x < 256; x++ {
		c1 := crcStep(base, byte(x))
		for y := 0; y < 256; y++ {
			if crcStep(c1, byte(y)) == crcUploadOK {
				return byte(x), byte(y)
			}
		}
	}
	return 0, 0
}

func crcStep(crc uint16, b byte) uint16 {
	crc ^= uint16(b)
	for i := 0; i < 8; i++ {
		if crc&1 != 0 {
			crc = crc>>1 ^ 0xA001
		} else {
			crc >>= 1
		}
	}
	return crc
}

// makeImage construye una imagen de 512 B con CRC válido y la versión pedida.
func makeImage(t *testing.T, version string) []byte {
	t.Helper()
	img := make([]byte, 512)
	if version != "" {
		copy(img[100:], version)
	}
	// Relleno con algo distinto de cero para que el CRC no sea trivial.
	for i := 0; i < 90; i++ {
		img[i] = byte(i * 7)
	}
	x, y := crcAppend(img[:510])
	img[510] = x
	img[511] = y
	return img
}

func TestInspectAcceptsValidImage(t *testing.T) {
	img := makeImage(t, "v0.1.0-8b49d69")
	info, err := Inspect(img)
	if err != nil {
		t.Fatalf("imagen válida rechazada: %v", err)
	}
	if info.Size != 512 {
		t.Errorf("size = %d, esperaba 512", info.Size)
	}
	if info.CRC != crcUploadOK {
		t.Errorf("crc = 0x%04x, esperaba 0xb001", info.CRC)
	}
	if info.Version != "v0.1.0-8b49d69" {
		t.Errorf("version = %q", info.Version)
	}
}

func TestInspectRejectsBadCRC(t *testing.T) {
	img := makeImage(t, "v0.1.0-8b49d69")
	img[10] ^= 0xff // rompe el CRC sin tocar el tamaño
	if _, err := Inspect(img); !errors.Is(err, ErrImageCRC) {
		t.Fatalf("esperaba ErrImageCRC, got %v", err)
	}
}

func TestInspectRejectsBadSize(t *testing.T) {
	img := makeImage(t, "")
	if _, err := Inspect(img[:511]); !errors.Is(err, ErrImageAlign) {
		t.Fatalf("esperaba ErrImageAlign, got %v", err)
	}
	big := make([]byte, MaxImageSize+ImageAlignment)
	if _, err := Inspect(big); !errors.Is(err, ErrImageTooLarge) {
		t.Fatalf("esperaba ErrImageTooLarge, got %v", err)
	}
	if _, err := Inspect(nil); !errors.Is(err, ErrImageEmpty) {
		t.Fatalf("esperaba ErrImageEmpty, got %v", err)
	}
}

func TestExtractVersionToleratesPadding(t *testing.T) {
	img := make([]byte, 64)
	copy(img[4:], "v0.1.0-ae6a44d3-dirty")
	if got := ExtractVersion(img); got != "v0.1.0-ae6a44d3-dirty" {
		t.Errorf("version = %q", got)
	}
	if got := ExtractVersion([]byte("sin version")); got != "" {
		t.Errorf("esperaba cadena vacía, got %q", got)
	}
}
