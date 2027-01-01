// switchfirmware.go — actualización de firmware de switches gestionados
// RTLPlayground desde la UI (#2354).
//
// Estos switches no tienen agente ni sysupgrade: se actualizan subiendo la
// imagen a su web (POST /upload). El server ya habla con esa consola en solo
// lectura (#639), así que reutiliza el mismo login para escribir, con dos
// reglas: la imagen se valida aquí antes de tocar la red y solo un flasheo a
// la vez por switch, con el sondeo de consola pausado mientras dura.
package httpapi

import (
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/auth"
	"github.com/gnacho/netpulse/server-go/internal/routerstore"
	"github.com/gnacho/netpulse/server-go/internal/switchfw"
)

// switchFwType es el tipo de fila de los switches gestionados por beacon.
const switchFwType = "managed-switch"

// switchFwRebootTimeout: lo que se espera a que el switch vuelva tras el
// reset que dispara el propio updater.
const switchFwRebootTimeout = 3 * time.Minute

// switchFwState: estado del último flasheo de un switch. Vive en memoria del
// proceso (igual que el sondeo de consola): un reinicio del server lo pierde,
// y no pasa nada, porque el switch ya lleva el firmware escrito.
type switchFwState struct {
	Status     string `json:"status"` // idle|uploading|rebooting|done|failed
	Version    string `json:"version,omitempty"`
	From       string `json:"from,omitempty"`
	Image      string `json:"image,omitempty"`
	Error      string `json:"error,omitempty"`
	StartedAt  int64  `json:"startedAt,omitempty"`
	FinishedAt int64  `json:"finishedAt,omitempty"`
}

type switchFwManager struct {
	mu     sync.Mutex
	pass   string
	client *switchfw.Client
	bySlug map[string]*switchFwState
}

func newSwitchFwManager(pass string) *switchFwManager {
	return &switchFwManager{pass: pass, client: switchfw.New(pass), bySlug: map[string]*switchFwState{}}
}

func (m *switchFwManager) state(slug string) switchFwState {
	m.mu.Lock()
	defer m.mu.Unlock()
	if st := m.bySlug[slug]; st != nil {
		return *st
	}
	return switchFwState{Status: "idle"}
}

// claim reserva el switch para un flasheo. Falla si ya hay uno en curso: dos
// subidas a la vez contra una web que atiende una petición cada vez acabarían
// en un flash a medias.
func (m *switchFwManager) claim(slug, from, image string) (func(status, version, errMsg string), error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if st := m.bySlug[slug]; st != nil && (st.Status == "uploading" || st.Status == "rebooting") {
		return nil, errSwitchFlashBusy
	}
	st := &switchFwState{Status: "uploading", From: from, Image: image, StartedAt: time.Now().Unix()}
	m.bySlug[slug] = st
	return func(status, version, errMsg string) {
		m.mu.Lock()
		defer m.mu.Unlock()
		s := m.bySlug[slug]
		if s == nil {
			return
		}
		s.Status = status
		s.Error = errMsg
		if version != "" {
			s.Version = version
		}
		if status == "done" || status == "failed" {
			s.FinishedAt = time.Now().Unix()
		}
	}, nil
}

var errSwitchFlashBusy = errSwitchFlash("switchfw: a flash is already running for this switch")

type errSwitchFlash string

func (e errSwitchFlash) Error() string { return string(e) }

// switchFwItem: una fila de la lista (un switch gestionado).
type switchFwItem struct {
	Slug    string `json:"slug"`
	Name    string `json:"name"`
	Host    string `json:"host"`
	Version string `json:"version,omitempty"`
	// Hostname: el nombre que el propio firmware reporta en
	// /information.json (#2356). Puede diferir de Name cuando un operador puso
	// un nombre a mano en el panel.
	Hostname  string          `json:"hostname,omitempty"`
	Images    []switchFwImage `json:"images"`
	Flash     switchFwState   `json:"flash"`
	Reachable bool            `json:"reachable"`
}

// switchFwImage: imagen guardada en el server para ese switch.
type switchFwImage struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	Version string `json:"version,omitempty"`
	ModTime int64  `json:"modTime"`
}

func (s *server) switchFwDir(slug string) string {
	return filepath.Join(s.cfg.DataDir, "firmware-switches", slug)
}

func (s *server) switchFwImages(slug string) []switchFwImage {
	entries, err := os.ReadDir(s.switchFwDir(slug))
	if err != nil {
		return []switchFwImage{}
	}
	out := make([]switchFwImage, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".bin") {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, switchFwImage{
			Name:    e.Name(),
			Size:    fi.Size(),
			Version: strings.TrimSuffix(e.Name(), ".bin"),
			ModTime: fi.ModTime().Unix(),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ModTime > out[j].ModTime })
	return out
}

func (s *server) registerSwitchFirmwareRoutes(mux *http.ServeMux) {
	if s.switchFw == nil || s.db == nil {
		return
	}

	// GET: switches gestionados con su versión conocida (sin forzar sondeo) y
	// las imágenes guardadas.
	mux.Handle("GET /api/switch-firmware", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routers := routerstore.ListRouters(s.db.DB)
		out := make([]switchFwItem, 0, len(routers))
		for _, r := range routers {
			if r.Type != switchFwType {
				continue
			}
			item := switchFwItem{
				Slug: r.ID, Name: r.Name, Host: r.Host,
				Images: s.switchFwImages(r.ID),
				Flash:  s.switchFw.state(r.ID),
			}
			if s.rtlConsole != nil {
				item.Version = s.rtlConsole.cachedVersion(r.ID)
				item.Hostname = s.rtlConsole.cachedHostname(r.ID)
			}
			out = append(out, item)
		}
		writeJSON(w, http.StatusOK, out)
	})))

	// GET de un switch: mismo item, para refrescar el estado del flasheo.
	mux.Handle("GET /api/switch-firmware/{slug}", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		rc, ok := s.switchFwRouter(slug)
		if !ok {
			writeError(w, http.StatusNotFound, "not_found", "switch no encontrado")
			return
		}
		item := switchFwItem{
			Slug: rc.ID, Name: rc.Name, Host: rc.Host,
			Images: s.switchFwImages(slug), Flash: s.switchFw.state(slug),
		}
		if s.rtlConsole != nil {
			item.Version = s.rtlConsole.cachedVersion(slug)
			item.Hostname = s.rtlConsole.cachedHostname(slug)
		}
		writeJSON(w, http.StatusOK, item)
	})))

	// POST image: sube la imagen al server, la valida y la guarda. No toca el
	// switch: es el paso previo, y sirve también para comprobar una imagen.
	mux.Handle("POST /api/switch-firmware/{slug}/image", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		if _, ok := s.switchFwRouter(slug); !ok {
			writeError(w, http.StatusNotFound, "not_found", "switch no encontrado")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, switchfw.MaxImageSize+(1<<20))
		if err := r.ParseMultipartForm(switchfw.MaxImageSize); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_body")
			return
		}
		defer r.MultipartForm.RemoveAll()
		f, _, err := r.FormFile("image")
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_body", "campo multipart 'image' requerido")
			return
		}
		defer f.Close()
		data := make([]byte, 0, switchfw.MaxImageSize)
		buf := make([]byte, 64<<10)
		for {
			n, rerr := f.Read(buf)
			data = append(data, buf[:n]...)
			if rerr != nil {
				break
			}
			if len(data) > switchfw.MaxImageSize {
				break
			}
		}
		info, err := switchfw.Inspect(data)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_image", err.Error())
			return
		}
		dir := s.switchFwDir(slug)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			writeError(w, http.StatusInternalServerError, "firmware_error", err.Error())
			return
		}
		name := "switch-unknown.bin"
		if info.Version != "" {
			name = info.Version + ".bin"
		}
		dest := filepath.Join(dir, filepath.Base(name))
		if err := os.WriteFile(dest, data, 0o600); err != nil {
			writeError(w, http.StatusInternalServerError, "firmware_error", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true, "version": info.Version, "size": info.Size,
			"crc": info.CRC, "name": filepath.Base(dest),
		})
	})))

	// POST flash: escribe la imagen en el switch. Exige confirmación explícita
	// (el slug) porque esta placa no tiene slot A/B: un corte a mitad de la
	// escritura obliga a recuperarla con pinza SPI.
	mux.Handle("POST /api/switch-firmware/{slug}/flash", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		rc, ok := s.switchFwRouter(slug)
		if !ok {
			writeError(w, http.StatusNotFound, "not_found", "switch no encontrado")
			return
		}
		var body struct {
			Confirm string `json:"confirm"`
			Image   string `json:"image"`
		}
		if st := readJSONBody(w, r, &body); st != 0 {
			writeBodyError(w, st, "invalid_body", "")
			return
		}
		if body.Confirm != slug {
			writeError(w, http.StatusBadRequest, "confirm_required", "confirm debe ser el slug del switch")
			return
		}
		images := s.switchFwImages(slug)
		var chosen *switchFwImage
		for i := range images {
			if body.Image == "" || images[i].Name == filepath.Base(body.Image) {
				chosen = &images[i]
				break
			}
		}
		if chosen == nil {
			writeError(w, http.StatusBadRequest, "no_image", "sube primero una imagen válida")
			return
		}
		data, err := os.ReadFile(filepath.Join(s.switchFwDir(slug), chosen.Name))
		if err != nil {
			writeError(w, http.StatusInternalServerError, "firmware_error", err.Error())
			return
		}
		info, err := switchfw.Inspect(data)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_image", err.Error())
			return
		}
		finish, err := s.switchFw.claim(slug, s.switchFwCurrentVersion(slug), chosen.Name)
		if err != nil {
			writeError(w, http.StatusConflict, "flash_in_progress", err.Error())
			return
		}
		go s.runSwitchFlash(rc.ID, rc.Host, chosen.Name, info, data, finish)
		writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "status": "uploading"})
	})))
}

// switchFwRouter resuelve el router por slug y comprueba que sea un switch
// gestionado (nunca se ofrece flashear un router OpenWrt por esta vía).
func (s *server) switchFwRouter(slug string) (routerstoreRouter, bool) {
	for _, r := range routerstore.ListRouters(s.db.DB) {
		if r.ID == slug && r.Type == switchFwType {
			return routerstoreRouter{ID: r.ID, Name: r.Name, Host: r.Host}, true
		}
	}
	return routerstoreRouter{}, false
}

// routerstoreRouter es la parte de la fila que usa este flujo.
type routerstoreRouter struct{ ID, Name, Host string }

func (s *server) switchFwCurrentVersion(slug string) string {
	if s.rtlConsole != nil {
		return s.rtlConsole.cachedVersion(slug)
	}
	return ""
}

// switchFwBase construye la URL de la consola del switch a partir del host del
// router. En producción siempre es http://<host>: la consola web del firmware
// no tiene TLS. Es variable para que los tests puedan apuntar a un switch falso
// escuchando en un puerto efímero.
var switchFwBase = func(host string) string { return "http://" + host }

// runSwitchFlash ejecuta el flasheo en background: login, subida, espera del
// reboot y verificación de la versión. Pausa el sondeo de consola mientras
// dura (la web del switch atiende una petición a la vez).
func (s *server) runSwitchFlash(slug, host, imageName string, info switchfw.Info, data []byte, finish func(status, version, errMsg string)) {
	if s.rtlConsole != nil {
		s.rtlConsole.pause(slug)
		defer s.rtlConsole.resume(slug)
	}
	base := switchFwBase(host)
	cookie, err := s.switchFw.client.Login(base)
	if err != nil {
		finish("failed", "", "login: "+err.Error())
		log.Printf("[netpulse:switchfw] %s login failed: %v", slug, err)
		return
	}
	if err := s.switchFw.client.Upload(base, cookie, imageName, data); err != nil {
		finish("failed", "", "upload: "+err.Error())
		log.Printf("[netpulse:switchfw] %s upload failed: %v", slug, err)
		return
	}
	log.Printf("[netpulse:switchfw] %s image accepted (%s, %d B), waiting for reboot", slug, info.Version, len(data))
	finish("rebooting", "", "")
	got, err := s.switchFw.client.WaitForVersion(base, info.Version, switchFwRebootTimeout)
	if err != nil {
		finish("failed", got, err.Error())
		log.Printf("[netpulse:switchfw] %s verification: %v", slug, err)
		return
	}
	finish("done", got, "")
	log.Printf("[netpulse:switchfw] %s now reports %s", slug, got)
}
