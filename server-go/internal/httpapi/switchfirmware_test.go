// switchfirmware_test.go — endpoints de firmware de switches gestionados
// (#2354): lista, subida validada y flasheo con confirmación.
package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"github.com/gnacho/netpulse/server-go/internal/routerstore"
	"github.com/gnacho/netpulse/server-go/internal/switchfw"
)

// addSwitchRouter da de alta un managed-switch apuntando al host dado.
func addSwitchRouter(t *testing.T, srv *testServer, name, host string) string {
	t.Helper()
	r, err := routerstore.AddRouter(srv.db.DB, routerstore.AddInput{
		Name: name, Host: host, Type: "managed-switch",
	})
	if err != nil {
		t.Fatalf("add router: %v", err)
	}
	return r.ID
}

// validImageFor construye una imagen con CRC de subida válido.
func validImageFor(t *testing.T) []byte {
	t.Helper()
	img := make([]byte, 512)
	copy(img[100:], "v0.1.0-8b49d69")
	for i := 0; i < 90; i++ {
		img[i] = byte(i * 3)
	}
	// Busca los dos bytes finales que dejan el CRC en 0xb001.
	step := func(crc uint16, b byte) uint16 {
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
	base := switchfw.CRC16(img[:510])
	found := false
	for x := 0; x < 256 && !found; x++ {
		c1 := step(base, byte(x))
		for y := 0; y < 256; y++ {
			if step(c1, byte(y)) == 0xb001 {
				img[510], img[511] = byte(x), byte(y)
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatal("no se pudo construir una imagen con CRC válido")
	}
	return img
}

func uploadImage(t *testing.T, base, path, cookie string, image []byte, field string) *http.Response {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile(field, "imagen.bin")
	if err != nil {
		t.Fatalf("multipart: %v", err)
	}
	if _, err := part.Write(image); err != nil {
		t.Fatalf("multipart write: %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("multipart close: %v", err)
	}
	req, err := http.NewRequest(http.MethodPost, base+path, &body)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if cookie != "" {
		req.Header.Set("Cookie", "session="+cookie)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	return res
}

func TestSwitchFirmwareListOnlyManagedSwitches(t *testing.T) {
	srv, _ := firmwareTestServer(t)
	cookie := adminCookieFor(t, srv)
	sw := addSwitchRouter(t, srv, "Switch SW", "192.168.1.5")
	addTestRouter(t, srv.db) // openwrt: no debe aparecer aquí

	res := get(t, srv.URL, "/api/switch-firmware", cookie)
	if res.StatusCode != 200 {
		t.Fatalf("status = %d", res.StatusCode)
	}
	arr := readJSONArray(t, res)
	if len(arr) != 1 {
		t.Fatalf("esperaba 1 switch, got %d", len(arr))
	}
	item := arr[0].(map[string]any)
	if item["slug"] != sw {
		t.Errorf("slug = %v, esperaba %s", item["slug"], sw)
	}
	if item["host"] != "192.168.1.5" {
		t.Errorf("host = %v", item["host"])
	}
}

func TestSwitchFirmwareUnknownSwitch(t *testing.T) {
	srv, _ := firmwareTestServer(t)
	cookie := adminCookieFor(t, srv)
	addTestRouter(t, srv.db)
	openwrt := addTestRouter(t, srv.db)

	if res := get(t, srv.URL, "/api/switch-firmware/"+openwrt, cookie); res.StatusCode != 404 {
		t.Errorf("openwrt por esta vía: status = %d, esperaba 404", res.StatusCode)
	}
	if res := get(t, srv.URL, "/api/switch-firmware/nadie", cookie); res.StatusCode != 404 {
		t.Errorf("slug inexistente: status = %d, esperaba 404", res.StatusCode)
	}
}

func TestSwitchFirmwareUploadRejectsBadImage(t *testing.T) {
	srv, _ := firmwareTestServer(t)
	cookie := adminCookieFor(t, srv)
	sw := addSwitchRouter(t, srv, "Switch SW", "192.168.1.5")

	res := uploadImage(t, srv.URL, "/api/switch-firmware/"+sw+"/image", cookie, []byte("no es una imagen"), "image")
	if res.StatusCode != 400 {
		t.Fatalf("status = %d, esperaba 400", res.StatusCode)
	}
	defer res.Body.Close()
	var body map[string]any
	_ = json.NewDecoder(res.Body).Decode(&body)
	if body["error"] != "invalid_image" {
		t.Errorf("error = %v, esperaba invalid_image", body["error"])
	}
}

func TestSwitchFirmwareUploadAcceptsValidImage(t *testing.T) {
	srv, _ := firmwareTestServer(t)
	cookie := adminCookieFor(t, srv)
	sw := addSwitchRouter(t, srv, "Switch SW", "192.168.1.5")

	res := uploadImage(t, srv.URL, "/api/switch-firmware/"+sw+"/image", cookie, validImageFor(t), "image")
	if res.StatusCode != 200 {
		t.Fatalf("status = %d, esperaba 200", res.StatusCode)
	}
	defer res.Body.Close()
	var body map[string]any
	_ = json.NewDecoder(res.Body).Decode(&body)
	if body["version"] != "v0.1.0-8b49d69" {
		t.Errorf("version = %v", body["version"])
	}

	// La imagen queda listada para ese switch.
	res = get(t, srv.URL, "/api/switch-firmware/"+sw, cookie)
	arr, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(arr), "v0.1.0-8b49d69.bin") {
		t.Errorf("la imagen no aparece en la lista: %s", arr)
	}
}

func TestSwitchFirmwareFlashNeedsConfirmation(t *testing.T) {
	srv, _ := firmwareTestServer(t)
	cookie := adminCookieFor(t, srv)
	sw := addSwitchRouter(t, srv, "Switch SW", "192.168.1.5")
	uploadImage(t, srv.URL, "/api/switch-firmware/"+sw+"/image", cookie, validImageFor(t), "image").Body.Close()

	res := postJSON(t, srv.URL, "/api/switch-firmware/"+sw+"/flash", `{"confirm":"otro"}`, cookie)
	if res.StatusCode != 400 {
		t.Fatalf("status = %d, esperaba 400", res.StatusCode)
	}
	res.Body.Close()
}

func TestSwitchFirmwareFlashWithoutImage(t *testing.T) {
	srv, _ := firmwareTestServer(t)
	cookie := adminCookieFor(t, srv)
	sw := addSwitchRouter(t, srv, "Switch SW", "192.168.1.5")

	res := postJSON(t, srv.URL, "/api/switch-firmware/"+sw+"/flash", `{"confirm":"`+sw+`"}`, cookie)
	if res.StatusCode != 400 {
		t.Fatalf("status = %d, esperaba 400 sin imagen", res.StatusCode)
	}
	res.Body.Close()
}
