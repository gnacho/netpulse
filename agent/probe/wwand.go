package probe

// Sonda de módems WWAN gestionados por `wwand` (#2408).
//
// Son dos llamadas: `ubus call wwand status` lista los módems y su estado, y
// `ubus call wwand modem_cells '{"modem":"<nombre>"}'` da la señal y las
// portadoras de uno de ellos. La segunda necesita el nombre que devuelve la
// primera, así que el orden importa.
//
// De la salida se guarda poco a propósito. `status` trae el motor de
// recuperación, el datapath, los clientes QMI y los plugins, que son internos
// del daemon y no describen el enlace; y trae `imei`, `imsi`, `iccid` y
// `msisdn`, que identifican a una persona y no hacen falta para dibujar una
// señal. De las celdas se guarda la servidora y las portadoras agregadas, no
// la lista de vecinas.
//
// `sim_name` sí entra: es la etiqueta que el propio usuario pone a la SIM, y
// sin ella un equipo con dos SIM no se puede distinguir en la interfaz.

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"
)

// Modem es un módem WWAN tal y como lo ve el panel.
type Modem struct {
	// Name es la clave que usa ubus (p. ej. "wwmodem_auto"). Se guarda porque
	// es el parámetro de `modem_cells` y porque un equipo puede llevar dos.
	Name string `json:"name"`
	// State es el estado del daemon: READY y compañía. Texto del firmware, no
	// un enumerado nuestro.
	State string `json:"state,omitempty"`
	// Rat es la tecnología en uso según el propio módem ("LTE", "5G-NSA").
	// Viene dada, no se infiere de qué celdas haya.
	Rat string `json:"rat,omitempty"`

	Manufacturer string `json:"manufacturer,omitempty"`
	Model        string `json:"model,omitempty"`
	Firmware     string `json:"firmware,omitempty"`
	// SimName es la etiqueta que el usuario dio a la SIM.
	SimName string `json:"simName,omitempty"`

	// Attached es si hay sesión de datos. El firmware lo dice en prosa
	// ("attached"), y el resto del panel razona con un booleano.
	Attached bool   `json:"attached"`
	Apn      string `json:"apn,omitempty"`

	// PinEnabled es si la SIM pide PIN: un equipo así no se recupera solo de
	// un corte de luz.
	PinEnabled bool `json:"pinEnabled"`
	// SimBlocked es el motivo del bloqueo cuando lo hay (vacío = no bloqueada).
	SimBlocked string `json:"simBlocked,omitempty"`

	// TempC es la temperatura del módulo. Puntero porque no todos la dan y un
	// cero sería una lectura glacial perfectamente creíble.
	TempC *int `json:"tempC,omitempty"`
	// ThermalMitigated es si el firmware está recortando por temperatura, que
	// es la explicación de un enlace lento que no se ve en la señal.
	ThermalMitigated bool `json:"thermalMitigated"`
	ThermalLevel     int  `json:"thermalLevel,omitempty"`

	ProtoErrors int `json:"protoErrors,omitempty"`
	QmiErrors   int `json:"qmiErrors,omitempty"`
	// TxTimeouts son los atascos de transmisión detectados por el daemon.
	TxTimeouts int `json:"txTimeouts,omitempty"`

	Roaming bool `json:"roaming"`
	// Operator es el nombre comercial de la red (plmn.description).
	Operator string `json:"operator,omitempty"`

	// Serving y Carriers llegan de `modem_cells`, que es una segunda llamada:
	// quedan nil si esa llamada no se hizo o no respondió, y el módem sigue
	// siendo válido sin ellas.
	Serving  *ServingCells `json:"serving,omitempty"`
	Carriers []Carrier     `json:"carriers,omitempty"`
}

// ServingCells es la celda por la que se sale, por tecnología. En NSA hay dos
// a la vez: el ancla LTE y la celda 5G.
type ServingCells struct {
	Lte *CellSignal `json:"lte,omitempty"`
	Nr  *CellSignal `json:"nr,omitempty"`
}

// CellSignal es una celda servidora. Las cuatro medidas son punteros porque la
// ausencia de una lectura y un cero no son lo mismo: 0 dB de SINR es un enlace
// mediocre pero real.
type CellSignal struct {
	// Mode solo lo trae la celda 5G: "NSA" o "SA".
	Mode     string  `json:"mode,omitempty"`
	Band     int     `json:"band,omitempty"`
	Arfcn    int     `json:"arfcn,omitempty"`
	Pci      int     `json:"pci,omitempty"`
	WidthMHz float64 `json:"widthMhz,omitempty"`

	RsrpDbm *float64 `json:"rsrpDbm,omitempty"`
	RsrqDb  *float64 `json:"rsrqDb,omitempty"`
	SinrDb  *float64 `json:"sinrDb,omitempty"`
	RssiDbm *float64 `json:"rssiDbm,omitempty"`
}

// Carrier es una portadora agregada. El ancho total del enlace es la suma de
// las activas, y se deja sin sumar a propósito: un total guardado se queda
// viejo, y la suma es una línea en la vista.
type Carrier struct {
	Rat      string  `json:"rat,omitempty"`
	Role     string  `json:"role,omitempty"` // PCC (la principal) o SCC
	Arfcn    int     `json:"arfcn,omitempty"`
	Pci      int     `json:"pci,omitempty"`
	WidthMHz float64 `json:"widthMhz,omitempty"`
	// Active: la principal siempre lo está y no trae `state`; las secundarias
	// pueden estar configuradas y apagadas, que es la diferencia entre el
	// ancho que el operador concede y el que de verdad se está usando.
	Active bool `json:"active"`
}

// --- formas crudas de ubus -------------------------------------------------
//
// Se declara solo lo que se lee. Ojo con los tipos: la misma magnitud cambia
// de forma según el camino por el que sale del firmware. `mnc` es un entero en
// `registration.plmn` y una cadena ("88") en `cells.serving.lte`, así que
// declararla como int rompería el decodificado entero de la respuesta. Aquí no
// se declara ninguna de las dos: el operador se toma de `plmn.description`.

type wwandStatusRaw struct {
	Modems map[string]wwandModemRaw `json:"modems"`
}

type wwandModemRaw struct {
	State        string `json:"state"`
	Rat          string `json:"rat"`
	Manufacturer string `json:"manufacturer"`
	Model        string `json:"model"`
	Firmware     string `json:"firmware"`
	SimName      string `json:"sim_name"`
	SimBlock     string `json:"sim_block"`
	ProtoErrors  int    `json:"proto_errors"`
	QmiErrors    int    `json:"qmi_errors"`

	Pin1 *struct {
		Enabled bool `json:"enabled"`
	} `json:"pin1"`
	Temperature *struct {
		Celsius *int `json:"celsius"`
	} `json:"temperature"`
	Thermal *struct {
		Mitigated bool `json:"mitigated"`
		Level     int  `json:"level"`
	} `json:"thermal"`
	AttachInfo *struct {
		StateText string `json:"state_text"`
		Apn       string `json:"apn"`
	} `json:"attach_info"`
	TxStall *struct {
		Timeouts int `json:"timeouts"`
	} `json:"tx_stall"`
	Registration *struct {
		Roaming bool `json:"roaming"`
		Plmn    *struct {
			Description string `json:"description"`
		} `json:"plmn"`
	} `json:"registration"`
}

type wwandCellsRaw struct {
	Signal *struct {
		Lte  *wwandSignalRaw `json:"lte"`
		Nr5g *wwandSignalRaw `json:"nr5g"`
		// Nr5gRsrq viaja FUERA del objeto nr5g, no dentro.
		Nr5gRsrq *float64 `json:"nr5g_rsrq"`
	} `json:"signal"`
	Cells *struct {
		Serving *struct {
			Lte *wwandServingRaw `json:"lte"`
			Nr  *wwandServingRaw `json:"nr"`
		} `json:"serving"`
		Ca []wwandCaRaw `json:"ca"`
	} `json:"cells"`
}

// wwandSignalRaw es `signal.lte` / `signal.nr5g`. Cuidado con `snr`: llega en
// décimas de decibelio (146 = 14,6 dB), mientras `rsrp`, `rsrq` y `rssi` del
// mismo objeto ya vienen en dB con su decimal. Normalizar el objeto entero por
// un solo factor sería erróneo para tres de los cuatro campos.
type wwandSignalRaw struct {
	Rsrp *float64 `json:"rsrp"`
	Rsrq *float64 `json:"rsrq"`
	Rssi *float64 `json:"rssi"`
	Snr  *float64 `json:"snr"`
}

// wwandServingRaw es `cells.serving.lte` / `.nr`. Aquí las medidas son enteros
// de dB ya escalados, y la celda LTE llama `earfcn` a lo que la 5G llama
// `arfcn`.
type wwandServingRaw struct {
	Mode     string   `json:"mode"`
	Band     int      `json:"band"`
	Earfcn   int      `json:"earfcn"`
	Arfcn    int      `json:"arfcn"`
	Pci      int      `json:"pci"`
	WidthMHz float64  `json:"bandwidth_mhz"`
	Rsrp     *float64 `json:"rsrp"`
	Rsrq     *float64 `json:"rsrq"`
	Rssi     *float64 `json:"rssi"`
	Sinr     *float64 `json:"sinr"`
}

type wwandCaRaw struct {
	Rat      string  `json:"rat"`
	Role     string  `json:"role"`
	Earfcn   int     `json:"earfcn"`
	Arfcn    int     `json:"arfcn"`
	Pci      int     `json:"pci"`
	WidthMHz float64 `json:"bandwidth_mhz"`
	// State ausente en la principal; 1 = secundaria activada.
	State *int `json:"state"`
}

// ParseWwandStatus decodifica `ubus call wwand status`. Devuelve nil si la
// salida no es JSON o no trae módems, que es lo que pasa en todo equipo sin
// `wwand`: la sección queda ausente del payload en vez de llegar vacía.
//
// Los módems salen ordenados por nombre para que dos rondas seguidas den el
// mismo payload; el mapa de ubus no tiene orden.
func ParseWwandStatus(out string) []Modem {
	out = strings.TrimSpace(out)
	if out == "" {
		return nil
	}
	var raw wwandStatusRaw
	if err := json.Unmarshal([]byte(out), &raw); err != nil {
		return nil
	}
	if len(raw.Modems) == 0 {
		return nil
	}
	names := make([]string, 0, len(raw.Modems))
	for name := range raw.Modems {
		names = append(names, name)
	}
	sort.Strings(names)

	mods := make([]Modem, 0, len(names))
	for _, name := range names {
		r := raw.Modems[name]
		m := Modem{
			Name:         name,
			State:        strings.TrimSpace(r.State),
			Rat:          strings.TrimSpace(r.Rat),
			Manufacturer: strings.TrimSpace(r.Manufacturer),
			Model:        strings.TrimSpace(r.Model),
			Firmware:     strings.TrimSpace(r.Firmware),
			SimName:      strings.TrimSpace(r.SimName),
			SimBlocked:   strings.TrimSpace(r.SimBlock),
			ProtoErrors:  r.ProtoErrors,
			QmiErrors:    r.QmiErrors,
		}
		if r.Pin1 != nil {
			m.PinEnabled = r.Pin1.Enabled
		}
		if r.Temperature != nil && r.Temperature.Celsius != nil {
			c := *r.Temperature.Celsius
			m.TempC = &c
		}
		if r.Thermal != nil {
			m.ThermalMitigated = r.Thermal.Mitigated
			m.ThermalLevel = r.Thermal.Level
		}
		if r.AttachInfo != nil {
			// El firmware responde en prosa; "attached" es el único valor que
			// significa que hay sesión.
			m.Attached = strings.EqualFold(strings.TrimSpace(r.AttachInfo.StateText), "attached")
			m.Apn = strings.TrimSpace(r.AttachInfo.Apn)
		}
		if r.TxStall != nil {
			m.TxTimeouts = r.TxStall.Timeouts
		}
		if r.Registration != nil {
			m.Roaming = r.Registration.Roaming
			if r.Registration.Plmn != nil {
				m.Operator = strings.TrimSpace(r.Registration.Plmn.Description)
			}
		}
		mods = append(mods, m)
	}
	return mods
}

// ApplyModemCells mete en un módem la señal y las portadoras de
// `ubus call wwand modem_cells`. No hace nada si la salida no sirve, de modo
// que un fallo de la segunda llamada deja el módem con lo que dio la primera
// en vez de descartarlo entero.
//
// La identidad de la celda (banda, arfcn, pci, ancho) y sus medidas salen de
// `cells.serving`, que es una foto coherente del mismo instante. `signal.*`
// solo rellena los huecos que esa deje, y nunca pisa un valor ya leído: las
// dos vienen por caminos distintos del firmware y mezclarlas campo a campo
// daría una celda que no existió en ningún momento.
func ApplyModemCells(m *Modem, out string) {
	if m == nil {
		return
	}
	out = strings.TrimSpace(out)
	if out == "" {
		return
	}
	var raw wwandCellsRaw
	if err := json.Unmarshal([]byte(out), &raw); err != nil {
		return
	}

	var serving ServingCells
	if raw.Cells != nil && raw.Cells.Serving != nil {
		serving.Lte = cellFromServing(raw.Cells.Serving.Lte)
		serving.Nr = cellFromServing(raw.Cells.Serving.Nr)
	}
	if raw.Signal != nil {
		serving.Lte = fillFromSignal(serving.Lte, raw.Signal.Lte, nil)
		serving.Nr = fillFromSignal(serving.Nr, raw.Signal.Nr5g, raw.Signal.Nr5gRsrq)
	}
	if serving.Lte != nil || serving.Nr != nil {
		m.Serving = &serving
	}

	if raw.Cells != nil {
		for _, c := range raw.Cells.Ca {
			arfcn := c.Arfcn
			if arfcn == 0 {
				arfcn = c.Earfcn
			}
			m.Carriers = append(m.Carriers, Carrier{
				Rat:      strings.TrimSpace(c.Rat),
				Role:     strings.TrimSpace(c.Role),
				Arfcn:    arfcn,
				Pci:      c.Pci,
				WidthMHz: c.WidthMHz,
				// Sin `state` es la principal, que está activa por definición;
				// con `state`, solo 1 cuenta como encendida.
				Active: c.State == nil || *c.State == 1,
			})
		}
	}
}

// cellFromServing traduce una celda de `cells.serving`. Devuelve nil para una
// celda ausente (`"nr": null` cuando el equipo va en LTE puro).
func cellFromServing(r *wwandServingRaw) *CellSignal {
	if r == nil {
		return nil
	}
	arfcn := r.Arfcn
	if arfcn == 0 {
		// La celda LTE lo llama earfcn.
		arfcn = r.Earfcn
	}
	return &CellSignal{
		Mode:     strings.TrimSpace(r.Mode),
		Band:     r.Band,
		Arfcn:    arfcn,
		Pci:      r.Pci,
		WidthMHz: r.WidthMHz,
		RsrpDbm:  copyFloat(r.Rsrp),
		RsrqDb:   copyFloat(r.Rsrq),
		RssiDbm:  copyFloat(r.Rssi),
		SinrDb:   copyFloat(r.Sinr),
	}
}

// fillFromSignal completa con `signal.*` los huecos de una celda. `rsrqAside`
// es el `nr5g_rsrq` que viaja fuera del objeto.
//
// Si no había celda servidora pero sí hay señal, se crea una celda solo con
// las medidas: hay firmwares que dan nivel sin identificar la celda, y un
// nivel sin banda sigue diciendo si la antena está puesta donde debe.
func fillFromSignal(c *CellSignal, s *wwandSignalRaw, rsrqAside *float64) *CellSignal {
	if s == nil && rsrqAside == nil {
		return c
	}
	if c == nil {
		c = &CellSignal{}
	}
	if s != nil {
		if c.RsrpDbm == nil {
			c.RsrpDbm = copyFloat(s.Rsrp)
		}
		if c.RsrqDb == nil {
			c.RsrqDb = copyFloat(s.Rsrq)
		}
		if c.RssiDbm == nil {
			c.RssiDbm = copyFloat(s.Rssi)
		}
		if c.SinrDb == nil && s.Snr != nil {
			// Décimas de decibelio por aquí, decibelios enteros por el otro
			// camino: 146 es 14,6 dB, no 146 dB.
			v := *s.Snr / 10
			c.SinrDb = &v
		}
	}
	if c.RsrqDb == nil && rsrqAside != nil {
		v := *rsrqAside
		c.RsrqDb = &v
	}
	if c.Band == 0 && c.Arfcn == 0 && c.Pci == 0 && c.WidthMHz == 0 &&
		c.RsrpDbm == nil && c.RsrqDb == nil && c.RssiDbm == nil && c.SinrDb == nil {
		// Ni identidad ni medidas: no hay celda que contar.
		return nil
	}
	return c
}

// CmdWwandStatus lista los módems. `2>/dev/null || true` para que un equipo
// sin el daemon devuelva vacío en vez de un error de shell, igual que el resto
// de sondas opcionales.
const CmdWwandStatus = "ubus call wwand status 2>/dev/null || true"

const (
	// DefaultModemInterval es el mínimo entre lecturas del módem, y no es la
	// cadencia general a propósito.
	//
	// Medido sobre la captura del reportero: la sección ocupa 841 bytes por
	// envío con un módem y cuatro portadoras, un 28% sobre un payload completo
	// de 2989. A la cadencia por defecto de 30 s eso son 72,7 MB al mes de los
	// que 25,1 MB son el fabricante, el modelo y el firmware, que no cambian
	// nunca. Son cifras que no significan nada en una fibra y bastante en el
	// equipo que precisamente lleva la SIM, que es el único que trae módem.
	//
	// Dos minutos es el mismo número que el reportero de #2444 pedía para su
	// CPE. Baja el coste a 18 MB al mes y empeora la resolución de la señal,
	// que es un intercambio y por eso se puede cambiar.
	DefaultModemInterval = 2 * time.Minute
	// ModemDisabled en Options.ModemInterval apaga la lectura del todo
	// (NETPULSE_MODEM_INTERVAL=0).
	ModemDisabled = time.Duration(-1)
)

// modemDue dice si toca leer el módem en esta ronda. Las rondas intermedias no
// mandan la sección, y el servidor conserva la última buena, igual que ya hace
// con el censo de cargas de trabajo.
func (p *Prober) modemDue() bool {
	p.modemMu.Lock()
	defer p.modemMu.Unlock()
	if p.modemInterval < 0 {
		return false
	}
	// El cero vale de "nunca leído" sin caso aparte: time.Since de un tiempo
	// vacío son dos mil años, así que la primera ronda siempre entra.
	if time.Since(p.lastModemAt) >= p.modemInterval {
		p.lastModemAt = time.Now()
		return true
	}
	return false
}

// nombreModemOK valida el nombre antes de meterlo en una línea de shell. Viene
// del firmware y no de un usuario, pero es una cadena ajena que acaba dentro de
// un comando, y la lista blanca cuesta menos que razonar sobre el escapado de
// ash.
func nombreModemOK(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '_' || r == '-' || r == '.':
		default:
			return false
		}
	}
	return true
}

// ProbeWwand lee los módems WWAN del equipo. Devuelve nil si `wwand` no está
// instalado, que es el caso de cualquier equipo que no sea un CPE móvil: la
// sección queda ausente del payload.
//
// Son dos llamadas por módem porque el firmware las separa así, y la segunda
// baja a hablar con el módulo por AT. Se hace en cada ronda porque la señal es
// justo lo que cambia entre una y otra; si resulta pesarle al equipo, el sitio
// de arreglarlo es una cadencia propia como la del escaneo de vecinas.
//
// Exportada porque `doctor` la usa para enseñar lo que se leería sin tener que
// empujar nada a ningún servidor.
func ProbeWwand(ctx context.Context, run Runner) []Modem {
	salida := func(cmd string, timeout time.Duration) string {
		out, err := run.Run(ctx, cmd, timeout)
		if err != nil {
			return ""
		}
		return out
	}
	mods := ParseWwandStatus(salida(CmdWwandStatus, 5*time.Second))
	for i := range mods {
		if !nombreModemOK(mods[i].Name) {
			continue
		}
		cmd := "ubus call wwand modem_cells '{\"modem\":\"" + mods[i].Name + "\"}' 2>/dev/null || true"
		ApplyModemCells(&mods[i], salida(cmd, 10*time.Second))
	}
	return mods
}

func copyFloat(v *float64) *float64 {
	if v == nil {
		return nil
	}
	f := *v
	return &f
}
