// client.go — cliente HTTP de la consola del switch RTLPlayground (#2354).
//
// Mismo protocolo que rtlconsole.go para leer (login + /information.json),
// más la subida de imagen: multipart POST /upload con el campo "uploadedfile",
// que es exactamente lo que hace la SPA del firmware (html/app.js). El switch
// sirve UNA petición a la vez y el login regenera la sesión global (#863), así
// que quien use este cliente tiene que serializar el acceso con el sondeo.
package switchfw

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ErrUnauthorized: la sesión no vale (caducó, el switch reinició o el
// password es incorrecto). El llamador decide si reintenta el login.
var ErrUnauthorized = errors.New("switchfw: session rejected")

// ErrChecksumRejected: el switch respondió que el CRC no cuadra. No aplicado.
var ErrChecksumRejected = errors.New("switchfw: the switch rejected the checksum")

// Client habla con la web de un switch RTLPlayground.
type Client struct {
	// Pass es el password de la web (el firmware usa "1234" por defecto y
	// NETPULSE_RTL_PASS lo sobreescribe, igual que el sondeo de consola).
	Pass string
	// LoginTimeout cubre el login y las consultas cortas.
	LoginTimeout time.Duration
	// UploadTimeout cubre la subida completa: el 8051 escribe 512 KB en flash
	// con una petición por página, así que va lento.
	UploadTimeout time.Duration
}

// New construye un cliente con los valores por defecto del server.
func New(pass string) *Client {
	if pass == "" {
		pass = "1234"
	}
	return &Client{Pass: pass, LoginTimeout: 8 * time.Second, UploadTimeout: 3 * time.Minute}
}

// DeviceInfo es lo que devuelve /information.json (solo los campos usados).
type DeviceInfo struct {
	Version string `json:"sw_ver"`
	Model   string `json:"hw_ver"`
	MAC     string `json:"mac_address"`
}

func (c *Client) shortClient() *http.Client {
	return &http.Client{
		Timeout: c.LoginTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// Login devuelve la cookie de sesión ("session=..."). El firmware responde 302
// con Set-Cookie; 200 también se acepta por si la versión cambia.
func (c *Client) Login(base string) (string, error) {
	form := url.Values{"pwd": {c.Pass}}
	req, err := http.NewRequest(http.MethodPost, base+"/login", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.shortClient().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusFound && resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("login HTTP %d", resp.StatusCode)
	}
	for _, ck := range resp.Cookies() {
		if ck.Name == "session" && ck.Value != "" {
			return ck.Name + "=" + ck.Value, nil
		}
	}
	return "", errors.New("login without session cookie")
}

// FetchInfo lee /information.json con una cookie dada.
func (c *Client) FetchInfo(base, cookie string) (DeviceInfo, error) {
	req, err := http.NewRequest(http.MethodGet, base+"/information.json", nil)
	if err != nil {
		return DeviceInfo{}, err
	}
	req.Header.Set("Cookie", cookie)
	resp, err := c.shortClient().Do(req)
	if err != nil {
		return DeviceInfo{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return DeviceInfo{}, ErrUnauthorized
	}
	if resp.StatusCode != http.StatusOK {
		return DeviceInfo{}, fmt.Errorf("information.json HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return DeviceInfo{}, err
	}
	var info DeviceInfo
	if err := json.Unmarshal(body, &info); err != nil {
		return DeviceInfo{}, fmt.Errorf("invalid information.json: %w", err)
	}
	return info, nil
}

// Upload envía la imagen a /upload. Respuesta buena: "OK: checksum verified,
// rebooting" (HTTP 200). Respuesta de CRC malo: HTTP 400 + ErrChecksumRejected.
// El switch reinicia en cuanto la respuesta sale, así que después de un Upload
// correcto no hay nada más que preguntarle hasta que vuelva.
func (c *Client) Upload(base, cookie, filename string, image []byte) error {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("uploadedfile", filename)
	if err != nil {
		return err
	}
	if _, err := part.Write(image); err != nil {
		return err
	}
	if err := mw.Close(); err != nil {
		return err
	}

	req, err := http.NewRequest(http.MethodPost, base+"/upload", &body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Cookie", cookie)

	client := &http.Client{
		Timeout: c.UploadTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	// Un corte de conexión justo después de escribir el flash es normal: el
	// firmware resetea en cuanto ACKea la respuesta. Se trata como éxito
	// solo si el cuerpo llegó a leerlo (ver abajo), así que aquí se propaga.
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	text, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	msg := strings.TrimSpace(string(text))
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return ErrUnauthorized
	case resp.StatusCode == http.StatusOK && strings.Contains(msg, "checksum verified"):
		return nil
	case resp.StatusCode == http.StatusBadRequest && strings.Contains(msg, "checksum failed"):
		return ErrChecksumRejected
	default:
		return fmt.Errorf("upload HTTP %d: %s", resp.StatusCode, msg)
	}
}

// WaitForVersion espera a que el switch vuelva y reporte la versión esperada.
// El reboot del 8051 + arranque completo tarda unos segundos, así que se
// reintenta hasta el timeout. Devuelve la versión observada (aunque no
// coincida) para que el llamador informe de un flash que no cambió nada.
func (c *Client) WaitForVersion(base, want string, timeout time.Duration) (string, error) {
	deadline := time.Now().Add(timeout)
	var last string
	for time.Now().Before(deadline) {
		time.Sleep(2 * time.Second)
		cookie, err := c.Login(base)
		if err != nil {
			continue
		}
		info, err := c.FetchInfo(base, cookie)
		if err != nil {
			continue
		}
		last = info.Version
		if want == "" || info.Version == want {
			return info.Version, nil
		}
	}
	if last == "" {
		return "", errors.New("switchfw: the switch did not come back within the timeout")
	}
	return last, fmt.Errorf("switchfw: the switch came back as %q, expected %q", last, want)
}
