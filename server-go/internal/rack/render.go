// render.go - elevacion del rack en SVG (#2591).
//
// Dibuja el mismo estado que el canvas (racks, numeracion U, montajes con
// sus faceplates y puertos, cables y etiquetas) como un SVG autonomo, sin
// recursos externos, para poder descargarlo o convertirlo a PNG en el
// navegador. Con Redact se reutiliza el export redactado: no sale ninguna
// MAC, etiqueta ni ubicacion privada.
package rack

import (
	"database/sql"
	"errors"
	"fmt"
	"html"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
)

// Mismas medidas que el canvas (app/src/components/rack/layout.ts).
const (
	svgUPx      = 48.0
	svgColPx    = svgUPx * 10.86 / 12.0
	svgRailPx   = 18.0
	svgHeaderPx = 24.0
	svgRackW    = svgRailPx*2 + 12*svgColPx
	svgMargin   = 24.0
	svgGap      = 36.0
)

// ErrNoRacks indica que no hay ningun rack que dibujar.
var ErrNoRacks = errors.New("rack: no racks to render")

// RenderOptions controla la elevacion exportada.
type RenderOptions struct {
	// RackID vacio = todos los racks, apilados en columna.
	RackID string
	// Theme: "dark" (por defecto) o "light".
	Theme string
	// Redact oculta MACs, etiquetas, nombres y ubicaciones.
	Redact bool
	// CableLabels dibuja la etiqueta de cada cable.
	CableLabels bool
	// Names resuelve el nombre visible de un dispositivo cuando el montaje
	// no trae label propia (se ignora con Redact).
	Names map[macaddr.MAC]string
	Now   time.Time
}

type svgPalette struct {
	bg, surface, elevated, border, borderStrong string
	text, textSecondary, textMuted              string
	accent, ok, tunnel, warn                    string
}

// Paleta derivada de los tokens de app/src/index.css.
var svgThemes = map[string]svgPalette{
	"dark": {
		bg: "#070B12", surface: "#0D1420", elevated: "#131C2C",
		border: "#1E2A3D", borderStrong: "#2A3A52",
		text: "#E8EEF7", textSecondary: "#9AA8BC", textMuted: "#5B6B82",
		accent: "#22D3EE", ok: "#34D399", tunnel: "#A78BFA", warn: "#FBBF24",
	},
	"light": {
		bg: "#F3F5F9", surface: "#FFFFFF", elevated: "#FFFFFF",
		border: "#E2E8F0", borderStrong: "#CBD5E1",
		text: "#0F172A", textSecondary: "#475569", textMuted: "#64748B",
		accent: "#0891B2", ok: "#059669", tunnel: "#7C3AED", warn: "#D97706",
	},
}

var svgHexColor = regexp.MustCompile(`^#[0-9a-fA-F]{3,8}$`)

type mountGeom struct {
	x, y, w, h float64
	ports      map[string][2]float64
}

// RenderSVG dibuja el rack (o todos) en SVG. Devuelve sql.ErrNoRows si el
// RackID pedido no existe y ErrNoRacks si no hay ninguno.
func RenderSVG(db *sql.DB, opts RenderOptions) ([]byte, error) {
	doc, err := Export(db, ExportOptions{Redact: opts.Redact, Now: opts.Now})
	if err != nil {
		return nil, err
	}
	th, ok := svgThemes[opts.Theme]
	if !ok {
		th = svgThemes["dark"]
	}
	racks := doc.Racks
	if opts.RackID != "" {
		found := false
		for _, r := range doc.Racks {
			if r.ID == opts.RackID {
				racks = []TransferRack{r}
				found = true
				break
			}
		}
		if !found {
			return nil, sql.ErrNoRows
		}
	}
	if len(racks) == 0 {
		return nil, ErrNoRacks
	}

	profs := map[string]TransferProfile{}
	for _, p := range doc.Profiles {
		profs[strings.ToUpper(p.MAC)] = p
	}
	mountsByRack := map[string][]TransferMount{}
	for _, m := range doc.Mounts {
		mountsByRack[m.RackID] = append(mountsByRack[m.RackID], m)
	}

	// Geometria global: cada rack en columna, sus montajes y puertos.
	geom := map[string]*mountGeom{}
	rackY := map[string]float64{}
	height := svgMargin
	y := svgMargin
	for _, r := range racks {
		rackY[r.ID] = y
		rh := svgHeaderPx + float64(r.UHeight)*svgUPx + 4
		for _, m := range mountsByRack[r.ID] {
			uH, colSpan := mountFootprint(m, profs)
			g := &mountGeom{
				x:     svgMargin + svgRailPx + float64(m.ColStart)*svgColPx,
				y:     y + svgHeaderPx + float64(r.UHeight-m.UStart-uH+1)*svgUPx,
				w:     float64(colSpan) * svgColPx,
				h:     float64(uH) * svgUPx,
				ports: map[string][2]float64{},
			}
			if m.DeviceMAC != "" {
				if p, ok := profs[strings.ToUpper(m.DeviceMAC)]; ok {
					for _, pt := range p.Ports {
						g.ports[pt.ID] = [2]float64{g.x + pt.X*g.w, g.y + pt.Y*g.h}
					}
				}
			} else {
				for _, pt := range accessoryPorts(m.FaceplateID) {
					g.ports[pt.ID] = [2]float64{g.x + pt.X*g.w, g.y + pt.Y*g.h}
				}
			}
			geom[m.ID] = g
		}
		y += rh + svgGap
	}
	height = y - svgGap + svgMargin
	width := svgRackW + 2*svgMargin

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%.0f" height="%.0f" viewBox="0 0 %.0f %.0f" font-family="system-ui, -apple-system, 'Segoe UI', Roboto, Helvetica, Arial, sans-serif">`,
		width, height, width, height)
	fmt.Fprintf(&b, `<rect width="%.0f" height="%.0f" fill="%s"/>`, width, height, th.bg)

	// Racks: marco, cabecera, numeracion U e interior con lineas de U.
	for _, r := range racks {
		ry := rackY[r.ID]
		rh := svgHeaderPx + float64(r.UHeight)*svgUPx + 4
		rx := svgMargin
		innerX := rx + svgRailPx
		innerY := ry + svgHeaderPx
		innerW := 12 * svgColPx
		innerH := float64(r.UHeight) * svgUPx
		fmt.Fprintf(&b, `<g>`)
		fmt.Fprintf(&b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" rx="6" fill="%s" stroke="%s" stroke-width="2"/>`,
			rx, ry, svgRackW, rh, th.surface, th.border)
		header := r.Name
		if r.Location != "" {
			header += " · " + r.Location
		}
		header = svgCleanText(header)
		fmt.Fprintf(&b, `<text x="%.2f" y="%.2f" text-anchor="middle" font-size="11" font-weight="600" fill="%s">%s</text>`,
			rx+svgRackW/2, ry+16, th.textSecondary, html.EscapeString(truncateRunes(header, 70)))
		topDown := r.Numbering == NumTopDown
		for i := 0; i < r.UHeight; i++ {
			labelU := r.UHeight - i
			if topDown {
				labelU = i + 1
			}
			fmt.Fprintf(&b, `<text x="%.2f" y="%.2f" text-anchor="end" font-size="11" font-weight="500" fill="%s">%d</text>`,
				rx+svgRailPx-3, ry+svgHeaderPx+float64(i)*svgUPx+svgUPx/2+4, th.textSecondary, labelU)
		}
		fmt.Fprintf(&b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="%s" stroke="%s" stroke-width="1"/>`,
			innerX, innerY, innerW, innerH, th.bg, th.border)
		for i := 1; i < r.UHeight; i++ {
			fmt.Fprintf(&b, `<line x1="%.2f" y1="%.2f" x2="%.2f" y2="%.2f" stroke="%s" stroke-width="1"/>`,
				innerX, innerY+float64(i)*svgUPx, innerX+innerW, innerY+float64(i)*svgUPx, th.border)
		}
		fmt.Fprintf(&b, `</g>`)
	}

	// Montajes: faceplate plana con LED neutro, nombre, puertos y sus labels.
	mountOrder := make([]string, 0, len(geom))
	for id := range geom {
		mountOrder = append(mountOrder, id)
	}
	sort.Strings(mountOrder)
	mountByID := map[string]TransferMount{}
	for _, m := range doc.Mounts {
		mountByID[m.ID] = m
	}
	// Para cables: mapa puerto->cableado (pinta el jack en verde).
	cabledPorts := map[string]bool{}
	for _, c := range doc.Cables {
		if _, ok := geom[c.FromMount]; ok {
			if _, ok := geom[c.ToMount]; ok {
				cabledPorts[c.FromMount+"\x00"+c.FromPort] = true
				cabledPorts[c.ToMount+"\x00"+c.ToPort] = true
			}
		}
	}
	for _, id := range mountOrder {
		m := mountByID[id]
		g := geom[id]
		plateColor := th.elevated
		var prof TransferProfile
		hasProf := false
		if m.DeviceMAC != "" {
			if p, ok := profs[strings.ToUpper(m.DeviceMAC)]; ok {
				prof, hasProf = p, true
				if svgHexColor.MatchString(p.Color) {
					plateColor = p.Color
				}
			}
		}
		fmt.Fprintf(&b, `<g>`)
		fmt.Fprintf(&b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" rx="2" fill="%s" stroke="%s" stroke-width="1"/>`,
			g.x, g.y, g.w, g.h, plateColor, th.borderStrong)
		// LED neutro (el estado vivo no forma parte del documento exportado).
		ledX := g.x + math.Max(6, 0.03*g.w)
		fmt.Fprintf(&b, `<circle cx="%.2f" cy="%.2f" r="3" fill="%s"/>`, ledX, g.y+g.h/2, th.textMuted)

		name := m.Label
		if !opts.Redact && name == "" && m.DeviceMAC != "" {
			if mac, err := macaddr.Parse(m.DeviceMAC); err == nil {
				name = opts.Names[mac]
			}
		}
		if name == "" && m.DeviceMAC == "" && !hasProf {
			// Accesorio sin label: su faceplate dice que es.
			name = m.FaceplateID
		}
		if name != "" {
			// Banda del nombre hasta donde empieza el primer puerto.
			avail := g.w - 26
			if hasProf && len(prof.Ports) > 0 {
				minX := 1.0
				for _, pt := range prof.Ports {
					if pt.X < minX {
						minX = pt.X
					}
				}
				if limit := minX*g.w - 8; limit < avail {
					avail = limit
				}
			}
			chars := int(avail / 6.1)
			if chars > 2 {
				fmt.Fprintf(&b, `<text x="%.2f" y="%.2f" font-size="11" font-weight="600" fill="%s">%s</text>`,
					g.x+math.Max(18, 0.09*g.w), g.y+g.h/2+4, th.textSecondary,
					html.EscapeString(truncateRunes(svgCleanText(name), chars)))
			}
		}
		if hasProf {
			for _, pt := range prof.Ports {
				pos, ok := g.ports[pt.ID]
				if !ok {
					continue
				}
				cabled := cabledPorts[id+"\x00"+pt.ID]
				fill := th.textMuted
				if cabled {
					fill = th.ok
				}
				hw := 5.0
				if pt.Kind != PortRJ45 {
					hw = 9.0
				}
				fmt.Fprintf(&b, `<rect x="%.2f" y="%.2f" width="%.2f" height="6" rx="1.5" fill="%s"/>`,
					pos[0]-hw, pos[1]-3, hw*2, fill)
				plabel := svgCleanText(portLabel(pt))
				if plabel != "" {
					ly := pos[1] + 11
					if ly > g.y+g.h-1 {
						ly = pos[1] - 6
					}
					fmt.Fprintf(&b, `<text x="%.2f" y="%.2f" text-anchor="middle" font-size="6" fill="%s">%s</text>`,
						pos[0], ly, th.textMuted, html.EscapeString(truncateRunes(plabel, 8)))
				}
			}
		} else {
			// Accesorios con bocas sembradas (patch panels): jacks sin numero.
			accPorts := accessoryPorts(m.FaceplateID)
			hw := 5.0
			if len(accPorts) > 24 {
				hw = 3.5
			}
			for _, pt := range accPorts {
				pos, ok := g.ports[pt.ID]
				if !ok {
					continue
				}
				fill := th.textMuted
				if cabledPorts[id+"\x00"+pt.ID] {
					fill = th.ok
				}
				fmt.Fprintf(&b, `<rect x="%.2f" y="%.2f" width="%.2f" height="5" rx="1" fill="%s"/>`,
					pos[0]-hw, pos[1]-2.5, hw*2, fill)
			}
		}
		fmt.Fprintf(&b, `</g>`)
	}

	// Cables: sobre los montajes, mismo arco colgante que el canvas.
	cables := make([]TransferCable, 0, len(doc.Cables))
	for _, c := range doc.Cables {
		if _, ok := geom[c.FromMount]; ok {
			if _, ok := geom[c.ToMount]; ok {
				cables = append(cables, c)
			}
		}
	}
	sort.Slice(cables, func(i, j int) bool { return cables[i].ID < cables[j].ID })
	for _, c := range cables {
		a := svgAnchor(geom[c.FromMount], c.FromPort)
		z := svgAnchor(geom[c.ToMount], c.ToPort)
		dist := math.Hypot(z[0]-a[0], z[1]-a[1])
		if dist < 1 {
			continue
		}
		sag := math.Min(dist*0.2, 70)
		px := (z[1] - a[1]) / dist
		py := -(z[0] - a[0]) / dist
		if py < 0 {
			px, py = -px, -py
		}
		cx := (a[0]+z[0])/2 + px*sag
		cy := (a[1]+z[1])/2 + py*sag
		stroke := th.textMuted
		if c.Type == CableFiber {
			stroke = th.tunnel
		}
		fmt.Fprintf(&b, `<path d="M %.2f %.2f Q %.2f %.2f %.2f %.2f" fill="none" stroke="%s" stroke-width="1.5" stroke-linecap="round"/>`,
			a[0], a[1], cx, cy, z[0], z[1], stroke)
		if opts.CableLabels && c.Label != "" {
			mx := (a[0] + 2*cx + z[0]) / 4
			my := (a[1] + 2*cy + z[1]) / 4
			fmt.Fprintf(&b, `<text x="%.2f" y="%.2f" text-anchor="middle" font-size="9" font-weight="600" fill="%s" paint-order="stroke" stroke="%s" stroke-width="3" stroke-linejoin="round">%s</text>`,
				mx, my+3, th.textSecondary, th.bg,
				html.EscapeString(truncateRunes(svgCleanText(c.Label), 28)))
		}
	}
	fmt.Fprintf(&b, `</svg>`)
	return []byte(b.String()), nil
}

// mountFootprint resuelve alto y ancho del montaje: perfil del dispositivo
// (o 1U por defecto) y catalogo de accesorios.
func mountFootprint(m TransferMount, profs map[string]TransferProfile) (uHeight, colSpan int) {
	if m.DeviceMAC != "" {
		if p, ok := profs[strings.ToUpper(m.DeviceMAC)]; ok {
			uHeight, colSpan = p.UHeight, p.ColSpan
			if uHeight < 1 {
				uHeight = 1
			}
			if colSpan < 1 {
				colSpan = RackColumns
			}
			return uHeight, colSpan
		}
		return 1, RackColumns
	}
	return AccessorySize(m.FaceplateID)
}

// svgAnchor devuelve el punto donde engancha un cable: el puerto si el
// perfil lo declara, si no el centro del montaje.
func svgAnchor(g *mountGeom, portID string) [2]float64 {
	if pos, ok := g.ports[portID]; ok {
		return pos
	}
	return [2]float64{g.x + g.w/2, g.y + g.h/2}
}

// portLabel replica portDisplay del canvas: label si existe, y si no el
// numero de las bocas p01/p02, o el id tal cual.
func portLabel(p Port) string {
	if p.Label != "" {
		return p.Label
	}
	if strings.HasPrefix(p.ID, "p") {
		rest := strings.TrimLeft(p.ID[1:], "0")
		if rest != "" && allDigits(rest) {
			return rest
		}
	}
	return p.ID
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return len(s) > 0
}

func svgCleanText(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	return strings.TrimSpace(s)
}

func truncateRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n == 1 {
		return string(r[:1])
	}
	return string(r[:n-1]) + "…"
}

// accessoryPorts replica las bocas que el canvas siembra en los accesorios:
// solo los patch panels tienen puertos (mismo reparto uniforme que
// layoutPortZone, ids p01..).
func accessoryPorts(faceplateID string) []Port {
	switch faceplateID {
	case "patch-panel-1u":
		return uniformPorts(2, 1)
	case "patch-panel-12p":
		return uniformPorts(12, 1)
	case "patch-panel-48p":
		return uniformPorts(48, 2)
	}
	return nil
}

func uniformPorts(n, rows int) []Port {
	if n <= 0 {
		return nil
	}
	if rows < 1 {
		rows = 1
	}
	perRow := (n + rows - 1) / rows
	out := make([]Port, 0, n)
	k := 0
	for r := 0; r < rows; r++ {
		inRow := perRow
		if rem := n - r*perRow; rem < inRow {
			inRow = rem
		}
		y := 0.5
		if rows > 1 {
			y = 0.26 + (0.74-0.26)*float64(r)/float64(rows-1)
		}
		for i := 0; i < inRow; i++ {
			k++
			x := (0.2 + 0.96) / 2
			if inRow > 1 {
				x = 0.2 + 0.76*float64(i)/float64(inRow-1)
			}
			out = append(out, Port{ID: fmt.Sprintf("p%02d", k), Kind: PortRJ45, X: x, Y: y})
		}
	}
	return out
}
