// modules.go — módulos de orquestación (Fase 10 + Fase 17.1). Cada módulo
// convierte un estado deseado + un escenario detectado en una lista de Ops
// allowlistedas.
//
// Módulos registrados (dispatch en httpapi/orchestr.go computeModuleDiff):
//   - adguard   → modules.go + adguard_probe.go (Fase 17.1)
//   - guestwifi → guestwifi.go (Fase 17.2)
//   - ddns      → ddns.go (Fase 17.3)
//   - sqm       → sqm.go (Fase 17.4)
//   - wireguard → wireguard.go (Fase 10.3)
//   - usteer    → usteer.go (sustituye a dawn; Fase 17.10)
//   - dawn      → dawn.go (legacy, sin dispatch; conservado por rollback/compat)
//
// Fase 17.1: AdGuardOps usa el AdGuardScenario (probe SSH del servidor) para
// elegir entre 4 métodos deterministas: apk | opkg | none (binario ya
// presente) | binary (download oficial de GitHub). Aborta con
// ErrManagedByFirmware si el router trae un fork de fabricante (GL.iNet).
package orchestr

import (
	"encoding/base64"
	"errors"
	"fmt"
	"slices"

	"github.com/gnacho/netpulse/agent/executor"
)

// adguardVersion es la versión del binario oficial a descargar en el escenario
// "binary". Actualizar cuando se quiera ofrecer una release más reciente.
const adguardVersion = "v0.107.62"

// adGuardDNSPort es el puerto donde AdGuard Home escucha el DNS (dns.port).
// Es fijo y separado del puerto de la UI (bind_port = AdGuardDesired.Port) para
// que dnsmasq reenvíe al resolutor y no a la UI web (issue #269). Elegido fuera
// del puerto 53 para no colisionar con dnsmasq, que sigue sirviendo la LAN en :53.
const adGuardDNSPort = "5353"

// ErrManagedByFirmware indica que el router trae un fork de AdGuard del
// fabricante (p. ej. GL.iNet gl-sdk4-adguardhome). El handler lo traduce a
// HTTP 422 para que el usuario lo vea en el dry-run antes de aplicar nada.
var ErrManagedByFirmware = errors.New("managed_by_firmware")

// AdGuardDesired es el estado deseado para el módulo AdGuard Home.
type AdGuardDesired struct {
	Enabled     bool   `json:"enabled"`
	Port        string `json:"port"`        // puerto HTTP de la UI de AdGuard (bind_port; default "3000")
	UpstreamDNS string `json:"upstreamDns"` // DNS upstream (default "1.1.1.1")
	// AllowNonGateway: permitir AdGuard en un router que no es el gateway.
	// El servidor lo exige para no rechazar con 422 adguard_gateway_only
	// (issue #120). El frontend lo expone como toggle "advanced".
	AllowNonGateway bool `json:"allowNonGateway,omitempty"`
}

// AdGuardOps genera las Ops para activar/desactivar AdGuard Home según el
// escenario detectado por el probe. Devuelve ErrManagedByFirmware si el router
// está gestionado por firmware de fabricante (no se toca).
func AdGuardOps(desired AdGuardDesired, sc AdGuardScenario) ([]executor.Op, error) {
	if sc.ManagedByFirmware {
		return nil, ErrManagedByFirmware
	}
	if sc.Dnsmasq == nil {
		return nil, errors.New("could not read dhcp.@dnsmasq[0] from the router")
	}
	if !desired.Enabled {
		return adGuardDisableOps(sc.Dnsmasq)
	}
	port := desired.Port
	if port == "" {
		port = "3000"
	}
	dns := desired.UpstreamDNS
	if dns == "" {
		dns = "1.1.1.1"
	}
	switch sc.InstallMethod() {
	case "none":
		// Binario oficial ya presente: solo configurar DNS + arrancar.
		return adGuardConfigOps(port, dns, sc.Dnsmasq), nil
	case "apk":
		install := executor.Op{Kind: "apk_install", Args: map[string]string{"package": "adguard-home"}, Desc: "Install AdGuard Home (apk)"}
		return append([]executor.Op{install}, adGuardConfigOps(port, dns, sc.Dnsmasq)...), nil
	case "opkg":
		install := executor.Op{Kind: "install", Args: map[string]string{"package": "adguard-home"}, Desc: "Install AdGuard Home (opkg)"}
		return append([]executor.Op{install}, adGuardConfigOps(port, dns, sc.Dnsmasq)...), nil
	default: // "binary": download oficial de GitHub.
		return adGuardBinaryOps(sc, port, dns), nil
	}
}

// adGuardConfigOps: asume AdGuard ya instalado (opkg/apk/binario presente).
// Arranca el servicio procd y, cuando tcp_check confirma que levantó en el
// puerto de la UI (bind_port), configura el DNS forwarding de dnsmasq hacia el
// puerto DNS de AdGuard (fijo, adGuardDNSPort). El puerto port es SOLO de la UI, no del resolver (issue #269).
func adGuardConfigOps(port, dns string, dnsmasq map[string][]string) []executor.Op {
	_ = dns // el upstream lo fija la config de AdGuard en write_file, no dnsmasq
	return append([]executor.Op{
		{Kind: "service", Args: map[string]string{"name": "adguardhome", "action": "enable"}, Desc: "Enable AdGuard Home on boot"},
		{Kind: "service", Args: map[string]string{"name": "adguardhome", "action": "start"}, Desc: "Start AdGuard Home"},
		{Kind: "tcp_check", Args: map[string]string{"host": "127.0.0.1", "port": port}, Desc: "Check AdGuard Home UI is listening"},
	}, adGuardForwardOps(dnsmasq)...)
}

// adGuardServer es la entrada `list server` de dnsmasq que apunta a AdGuard.
const adGuardServer = "127.0.0.1#" + adGuardDNSPort

// adGuardNoResolvMark recuerda que el noresolv lo puso este módulo, para no
// quitar al desactivar uno que ya tuviera el usuario.
const adGuardNoResolvMark = "np_noresolv"

func dnsmasqOp(kind, option, value, desc string) executor.Op {
	args := map[string]string{"config": "dhcp", "section": "@dnsmasq[0]", "option": option}
	if value != "" {
		args["value"] = value
	}
	return executor.Op{Kind: kind, Args: args, Desc: desc}
}

// adGuardForwardOps: dnsmasq reenvía a AdGuard y deja de leer resolv.conf. Va
// detrás de arrancar AdGuard y comprueba antes su puerto DNS: con noresolv, un
// AdGuard que no contesta deja la red sin DNS. Los `server` del usuario se
// conservan.
func adGuardForwardOps(dnsmasq map[string][]string) []executor.Op {
	ops := []executor.Op{
		{Kind: "tcp_check", Args: map[string]string{"host": "127.0.0.1", "port": adGuardDNSPort}, Desc: "Check AdGuard Home DNS is listening on port " + adGuardDNSPort},
	}
	servers := dnsmasq["server"]
	if len(servers) == 1 && servers[0] == adGuardServer {
		// Puede ser la opción suelta que escribían versiones anteriores, que
		// dnsmasq no lee: se rehace como lista.
		ops = append(ops, dnsmasqOp("uci_delete", "server", "", "Rewrite the AdGuard DNS forwarding as a list"))
		servers = nil
	}
	if !slices.Contains(servers, adGuardServer) {
		ops = append(ops, dnsmasqOp("uci_add_list", "server", adGuardServer, "Forward DNS to AdGuard on port "+adGuardDNSPort))
	}
	if !uciEnabled(dnsmasq["noresolv"]) {
		ops = append(ops,
			dnsmasqOp("uci_set", "noresolv", "1", "Don't use /etc/resolv.conf"),
			dnsmasqOp("uci_set", adGuardNoResolvMark, "1", "Remember that NetPulse set noresolv"))
	}
	ops = append(ops, dropLegacyNoResolv(dnsmasq)...)
	return append(ops,
		executor.Op{Kind: "uci_commit", Args: map[string]string{"config": "dhcp"}, Desc: "Commit DHCP changes"},
		executor.Op{Kind: "service", Args: map[string]string{"name": "dnsmasq", "action": "restart"}, Desc: "Restart dnsmasq to apply DNS forwarding"},
	)
}

// dropLegacyNoResolv quita el `no_resolv` de versiones anteriores, un nombre
// que dnsmasq no conoce.
func dropLegacyNoResolv(dnsmasq map[string][]string) []executor.Op {
	if _, ok := dnsmasq["no_resolv"]; !ok {
		return nil
	}
	return []executor.Op{dnsmasqOp("uci_delete", "no_resolv", "", "Remove the old no_resolv option")}
}

func uciEnabled(values []string) bool {
	return len(values) == 1 && slices.Contains([]string{"1", "on", "true", "yes", "enabled"}, values[0])
}

// adGuardDisableOps: quita de dnsmasq solo lo que puso el módulo y
// para/deshabilita AdGuard. No desinstala el paquete ni borra el binario
// (idempotente para re-activar). `uci delete` falla si la opción no existe,
// así que solo se borra lo que el sondeo ha visto.
func adGuardDisableOps(dnsmasq map[string][]string) ([]executor.Op, error) {
	var ops []executor.Op
	if servers := dnsmasq["server"]; slices.Contains(servers, adGuardServer) {
		ops = append(ops, dnsmasqOp("uci_delete", "server", "", "Remove AdGuard DNS forwarding"))
		for _, server := range servers {
			if server == adGuardServer {
				continue
			}
			keep := dnsmasqOp("uci_add_list", "server", server, "Keep DNS server "+server)
			if err := executor.Validate(keep); err != nil {
				return nil, fmt.Errorf("cannot keep DNS server %q: %w", server, err)
			}
			ops = append(ops, keep)
		}
	}
	if _, ok := dnsmasq[adGuardNoResolvMark]; ok {
		if _, ok := dnsmasq["noresolv"]; ok {
			ops = append(ops, dnsmasqOp("uci_delete", "noresolv", "", "Restore /etc/resolv.conf usage"))
		}
		ops = append(ops, dnsmasqOp("uci_delete", adGuardNoResolvMark, "", "Forget the noresolv mark"))
	}
	ops = append(ops, dropLegacyNoResolv(dnsmasq)...)
	if len(ops) > 0 {
		ops = append(ops,
			executor.Op{Kind: "uci_commit", Args: map[string]string{"config": "dhcp"}, Desc: "Commit DHCP changes"},
			executor.Op{Kind: "service", Args: map[string]string{"name": "dnsmasq", "action": "restart"}, Desc: "Restart dnsmasq"})
	}
	return append(ops,
		executor.Op{Kind: "service", Args: map[string]string{"name": "adguardhome", "action": "disable"}, Desc: "Disable AdGuard Home on boot"},
		executor.Op{Kind: "service", Args: map[string]string{"name": "adguardhome", "action": "stop"}, Desc: "Stop AdGuard Home"},
	), nil
}

// adGuardBinaryOps: escenario "binary" (download oficial de GitHub + init procd).
// Plan: download → extract → mv binario → chmod → write config →
// write init.d → chmod init.d → enable + start service → tcp_check UI →
// adGuardForwardOps.
//
// La estructura del tarball oficial es `AdGuardHome/AdGuardHome` (binario) +
// README/LICENSE/homepage; por eso se extrae a /tmp y se mueve solo el binario.
func adguardSHA256(suffix string) string {
	switch suffix {
	case "386":
		return "617958e1423e300fe199bccce610c95d589ba1511dc2ffacfb9336146c1d39b6"
	case "amd64":
		return "b07c392732ac63c4f79eb374cacec002be4bd9105a47dced0c5c41d8e34e3ade"
	case "arm64":
		return "98404a4ab26c71a59d5b7fc9d24c061cd5d4439a77822cfb73909f8e39fefd46"
	case "armv5":
		return "382f02fc746d67dc5d3ec1d172e22185b30bd9f6a1b7fa836e12e16683a5c47f"
	case "armv6":
		return "5df2b92f9c3869d93310f8ab19f7eee8988f510f3e5cecd239c8fe7bbb442ac8"
	case "armv7":
		return "aac52acd7932297f6120f999ea70bd49fefc3c22c7c461d734c5248edf35878c"
	case "mips":
		return "e2332387d2d8e5df4f9da3fe4321e067f781aba63eb31790e38cc29d223f6900"
	case "mipsle":
		return "9ab35c8d04167fc473d5b81df5b69f5be91a56652b4445e76755a07c6ab5a8e3"
	case "mips64":
		return "29e72436c015f8c5f6acbefb070ffb275cbd02c2f986426abb797ef54707be9f"
	case "mips64le":
		return "4edefe4eb49ef1a88e72c7845482a38ee1b400dd69875b3972ca38b9c075c6b4"
	case "ppc64le":
		return "9ec1a95db8d7ca43e0fccfb826e8706059898791ef16a6c3ccdf2b620cb0b2d2"
	default:
		return ""
	}
}

func adGuardBinaryOps(sc AdGuardScenario, port, dns string) []executor.Op {
	suffix := sc.AdguardSuffix
	if suffix == "" {
		suffix = "arm64" // fallback razonable (la mayoría de routers OpenWrt modernos)
	}
	url := fmt.Sprintf("https://github.com/AdguardTeam/AdGuardHome/releases/download/%s/AdGuardHome_linux_%s.tar.gz", adguardVersion, suffix)
	config := fmt.Sprintf(adGuardConfigTemplate, port, dns)
	return append([]executor.Op{
		{Kind: "download", Args: map[string]string{"url": url, "dest": "/tmp/AdGuardHome.tar.gz", "sha256": adguardSHA256(suffix)}, Desc: "Download AdGuard Home " + adguardVersion + " (" + suffix + ")"},
		{Kind: "extract_tarball", Args: map[string]string{"src": "/tmp/AdGuardHome.tar.gz", "dest": "/tmp/agh-inst"}, Desc: "Extract tarball to /tmp/agh-inst"},
		{Kind: "mv", Args: map[string]string{"src": "/tmp/agh-inst/AdGuardHome/AdGuardHome", "dest": "/usr/bin/AdGuardHome"}, Desc: "Install AdGuardHome binary to /usr/bin"},
		{Kind: "chmod", Args: map[string]string{"mode": "0755", "path": "/usr/bin/AdGuardHome"}, Desc: "Make binary executable"},
		{Kind: "write_file", Args: map[string]string{"path": "/etc/AdGuardHome/AdGuardHome.yaml", "content_b64": base64.StdEncoding.EncodeToString([]byte(config))}, Desc: "Write AdGuardHome config"},
		{Kind: "write_file", Args: map[string]string{"path": "/etc/init.d/adguardhome", "content_b64": base64.StdEncoding.EncodeToString([]byte(adGuardInitScript))}, Desc: "Write procd init script"},
		{Kind: "chmod", Args: map[string]string{"mode": "0755", "path": "/etc/init.d/adguardhome"}, Desc: "Make init script executable"},
		{Kind: "service", Args: map[string]string{"name": "adguardhome", "action": "enable"}, Desc: "Enable AdGuard Home on boot"},
		{Kind: "service", Args: map[string]string{"name": "adguardhome", "action": "start"}, Desc: "Start AdGuard Home"},
		{Kind: "tcp_check", Args: map[string]string{"host": "127.0.0.1", "port": port}, Desc: "Check AdGuard Home UI is listening"},
	}, adGuardForwardOps(sc.Dnsmasq)...)
}

// adGuardConfigTemplate: config YAML mínimo de AdGuard Home para primer
// arranque sin wizard. %s = bind_port (HTTP admin UI), %s = upstream DNS.
// El DNS escucha en 0.0.0.0:<adGuardDNSPort> (fijo, separado de la UI);
// dnsmasq sigue en :53 sirviendo la LAN y reenvía a AdGuard en ese puerto.
const adGuardConfigTemplate = `bind_port: %s
users: []
dns:
  bind_hosts:
    - 0.0.0.0
  port: ` + adGuardDNSPort + `
  upstream_dns:
    - %s
  protection_enabled: true
  filtering_enabled: true
`

// adGuardInitScript: servicio procd de OpenWrt para AdGuard Home. respawn
// automático si cae; logs a stdout/stderr (logread).
const adGuardInitScript = `#!/bin/sh /etc/rc.common
START=99
USE_PROCD=1
start_service() {
    procd_open_instance
    procd_set_param command /usr/bin/AdGuardHome -c /etc/AdGuardHome/AdGuardHome.yaml
    procd_set_param respawn
    procd_set_param stdout 1
    procd_set_param stderr 1
    procd_close_instance
}
`
