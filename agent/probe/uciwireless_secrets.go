package probe

import (
	"regexp"
	"strings"
)

// uciWirelessSecretPattern matches the `uci show wireless` lines that hold a
// secret (#2660): Wi-Fi and WEP keys, SAE, RADIUS and EAP passwords, the WPS
// PIN and the 802.11r key lists. It matches families of option names, since a
// list of exact ones let several through. It is anchored on
// <package>.<section>.<option>=, so neither a value nor a section name can
// drop a line. The syntax is common to BusyBox grep -E and Go's regexp: the
// agent filters with the first and the server with the second.
const uciWirelessSecretPattern = `^[^.=]+\.[^.=]+\.(key[0-9]*|sae_key|wps_pin|[a-z0-9_]*(psk|password|passwd|pwd|secret)[0-9]*|r[01]kh)=`

var uciWirelessSecretRe = regexp.MustCompile(uciWirelessSecretPattern)

// StripWirelessSecrets removes the secret lines from a wireless dump. The
// server applies it to every push and to the state it has stored, because
// agents older than 3.0.66 still send some of them.
func StripWirelessSecrets(dump string) string {
	if dump == "" {
		return dump
	}
	lines := strings.Split(dump, "\n")
	kept := lines[:0]
	for _, line := range lines {
		if !uciWirelessSecretRe.MatchString(line) {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}
