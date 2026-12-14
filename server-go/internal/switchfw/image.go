// image.go — validación local de una imagen de firmware RTLPlayground (#2354).
//
// El updater del switch (handle_post en httpd.c) escribe la imagen en
// FIRMWARE_UPLOAD_START y solo la da por buena si el CRC16 de TODO el fichero,
// con los dos bytes de CRC ya dentro, vale 0xb001. Comprobarlo aquí evita
// mandar por USB/TCP una imagen que el switch rechazaría tras escribir medio
// flash, que es justo el escenario con riesgo.
package switchfw

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
)

const (
	// MaxImageSize es el tope que acepta el propio firmware (max_upload en
	// httpd.c): 1024576 bytes. Cualquier cosa mayor se rechaza sin abrir
	// conexión con el switch.
	MaxImageSize = 1024576
	// ImageAlignment: el updater escribe de bloque en bloque (FLASH_BUF_SIZE
	// 512 en rtlplayground.c), así que el tamaño tiene que ser múltiplo.
	ImageAlignment = 512
	// crcUploadOK es el valor que el firmware exige (crc_final == 0xb001).
	crcUploadOK = 0xb001
)

var (
	ErrImageEmpty    = errors.New("switchfw: empty image")
	ErrImageTooLarge = errors.New("switchfw: image exceeds the firmware limit")
	ErrImageAlign    = errors.New("switchfw: image size is not a multiple of 512 bytes")
	ErrImageCRC      = errors.New("switchfw: image CRC is not 0xb001")
)

// versionRe extrae la versión embebida por el build (version.h):
// "v0.1.0-<sha corto>", con el sufijo "-dirty" de los builds con cambios.
var versionRe = regexp.MustCompile(`v0\.1\.0-[0-9a-f]{7,40}(?:-dirty)?`)

// Info describe una imagen ya validada.
type Info struct {
	Version string `json:"version"` // cadena de versión embebida, si aparece
	Size    int    `json:"size"`
	CRC     uint16 `json:"crc"` // CRC sobre el fichero completo (0xb001 si es válida)
}

// CRC16 calcula el CRC del firmware: polinomio reflejado 0xA001, init 0,
// sobre todos los bytes. Es la misma rutina que crc16.asm del firmware y la
// que usa tools/crc_calculator.c.
func CRC16(data []byte) uint16 {
	var crc uint16
	for _, b := range data {
		crc ^= uint16(b)
		for i := 0; i < 8; i++ {
			if crc&1 != 0 {
				crc = crc>>1 ^ 0xA001
			} else {
				crc >>= 1
			}
		}
	}
	return crc
}

// Inspect valida la imagen y devuelve su versión y su CRC. Un error de aquí
// significa que la imagen NO debe llegar al switch.
func Inspect(data []byte) (Info, error) {
	if len(data) == 0 {
		return Info{}, ErrImageEmpty
	}
	if len(data) > MaxImageSize {
		return Info{}, ErrImageTooLarge
	}
	if len(data)%ImageAlignment != 0 {
		return Info{}, ErrImageAlign
	}
	crc := CRC16(data)
	if crc != crcUploadOK {
		return Info{}, fmt.Errorf("%w (got 0x%04x)", ErrImageCRC, crc)
	}
	return Info{Version: ExtractVersion(data), Size: len(data), CRC: crc}, nil
}

// ExtractVersion saca la versión embebida en la imagen. Devuelve "" si el
// build no dejó la cadena (no invalida la imagen, solo la hace más difícil de
// verificar después del flash).
func ExtractVersion(data []byte) string {
	m := versionRe.Find(bytes.ReplaceAll(data, []byte{0}, []byte{' '}))
	return string(m)
}
