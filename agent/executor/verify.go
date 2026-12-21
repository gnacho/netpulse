package executor

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
)

// AffectedConfigs lists the UCI configs a plan touches, in first-seen order.
// The server uses the same list to record what the plan was built against.
func AffectedConfigs(ops []Op) []string { return affectedConfigs(ops) }

// secretUCIOptions are the UCI option names left out of the state digest.
// Hashing a low-entropy Wi-Fi key or password would let anyone who reads the
// stored digest brute-force it.
var secretUCIOptions = map[string]bool{
	"key":           true,
	"password":      true,
	"passwd":        true,
	"pass":          true,
	"psk":           true,
	"secret":        true,
	"token":         true,
	"api_key":       true,
	"private_key":   true,
	"preshared_key": true,
	"sae_password":  true,
	"preauth":       true,
}

// normalizeForDigest strips secret lines and cosmetic differences so the
// server (reading `uci export` over SSH) and the agent (running it locally)
// hash the same config to the same value.
func normalizeForDigest(content string) string {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(content, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 && (fields[0] == "option" || fields[0] == "list") &&
			secretUCIOptions[strings.ToLower(fields[1])] {
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// DigestConfig returns the state digest of a UCI config export. An absent or
// unreadable export digests the empty string, which is the same value the
// server records when /etc/config/<name> does not exist yet.
func DigestConfig(content string) string {
	sum := sha256.Sum256([]byte(normalizeForDigest(content)))
	return hex.EncodeToString(sum[:])
}

// CheckVerify re-reads the configs the plan was created against and returns
// the first one whose digest changed. An empty verify map is never stale.
func (e *Executor) CheckVerify(verify map[string]string) (string, bool) {
	if len(verify) == 0 {
		return "", false
	}
	configs := make([]string, 0, len(verify))
	for cfg := range verify {
		configs = append(configs, cfg)
	}
	sort.Strings(configs)
	for _, cfg := range configs {
		var out string
		if stdout, code := e.run.Run("uci", "export", cfg); code == 0 {
			out = stdout
		}
		if DigestConfig(out) != verify[cfg] {
			return cfg, true
		}
	}
	return "", false
}

// ApplyWithVerify runs Apply after checking that the affected configs still
// hash to what the plan was created against. A mismatch is refused with
// status plan_stale before anything is snapshotted or staged (#2466). An
// empty or nil verify map keeps the old behaviour.
func (e *Executor) ApplyWithVerify(ops []Op, verify map[string]string) ApplyResult {
	start := e.now()
	if cfg, stale := e.CheckVerify(verify); stale {
		return ApplyResult{
			Status:     "plan_stale",
			Error:      fmt.Sprintf("config %s changed since the plan was created", cfg),
			DurationMs: ms(e.now(), start),
		}
	}
	return e.applyChecked(ops, start)
}
