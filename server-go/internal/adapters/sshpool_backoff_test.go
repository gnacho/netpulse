package adapters

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/alerts"
	"github.com/gnacho/netpulse/server-go/internal/config"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

const backoffTestHost = "192.0.2.10"

// Los tres fallos de dial que el resto del servidor trata de forma distinta,
// con la misma envoltura que les pone el handshake de x/crypto.
var (
	errDialHostKey = fmt.Errorf("ssh: handshake failed: %w",
		&HostKeyChangedError{Host: backoffTestHost + ":22", OldFP: "SHA256:old", NewFP: "SHA256:new"})
	errDialAuth    = errors.New("ssh: handshake failed: ssh: unable to authenticate, attempted methods [none publickey], no supported methods remain")
	errDialTimeout = &net.OpError{Op: "dial", Net: "tcp", Err: os.ErrDeadlineExceeded}
)

// failingDial sustituye dialTCP por un fallo fijo y cuenta los intentos.
func failingDial(pool *SSHPool, err error) *atomic.Int32 {
	var dials atomic.Int32
	pool.dialTCP = func(string, string, *ssh.ClientConfig) (*ssh.Client, error) {
		dials.Add(1)
		return nil, err
	}
	return &dials
}

// expireBackoff da por cumplido el enfriamiento sin esperarlo.
func expireBackoff(pool *SSHPool, host string) {
	pool.mu.Lock()
	defer pool.mu.Unlock()
	pool.conns[poolKey(host)].notUntil = time.Time{}
}

// Durante el backoff el error sigue diciendo por qué falló el último dial, sin
// volver a marcar ni alargar la espera.
func TestDialBackoffKeepsCause(t *testing.T) {
	cases := []struct {
		name        string
		dialErr     error
		wantHostKey bool
		wantAuth    bool
	}{
		{name: "clave de host cambiada", dialErr: errDialHostKey, wantHostKey: true},
		{name: "credencial rechazada", dialErr: errDialAuth, wantAuth: true},
		{name: "timeout", dialErr: errDialTimeout},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			pool := newTestPool(t)
			dials := failingDial(pool, c.dialErr)
			if _, err := pool.dial(backoffTestHost); err == nil {
				t.Fatal("el primer dial debía fallar")
			}
			until := pool.conns[backoffTestHost].notUntil

			_, err := pool.dial(backoffTestHost)
			if err == nil || !strings.Contains(err.Error(), "in backoff after 1 failures") {
				t.Fatalf("esperaba el error de backoff, obtuve: %v", err)
			}
			if !errors.Is(err, c.dialErr) {
				t.Errorf("el backoff perdió la causa: %v", err)
			}
			var hk *HostKeyChangedError
			if got := errors.As(err, &hk); got != c.wantHostKey {
				t.Errorf("HostKeyChangedError = %v, esperaba %v: %v", got, c.wantHostKey, err)
			}
			var ae *SSHAuthError
			if got := errors.As(err, &ae); got != c.wantAuth {
				t.Errorf("SSHAuthError = %v, esperaba %v: %v", got, c.wantAuth, err)
			}
			if remoteExited(err) {
				t.Errorf("un backoff no es un comando ejecutado en el router: %v", err)
			}
			if n := dials.Load(); n != 1 {
				t.Errorf("dials = %d, esperaba 1: el backoff no debe marcar", n)
			}
			if got := pool.conns[backoffTestHost].notUntil; !got.Equal(until) {
				t.Errorf("la llamada en backoff movió la espera de %v a %v", until, got)
			}
		})
	}
}

// La causa es la del último dial: un fallo posterior sustituye a la anterior.
func TestDialBackoffReplacesCause(t *testing.T) {
	pool := newTestPool(t)
	failingDial(pool, errDialHostKey)
	_, _ = pool.dial(backoffTestHost)
	expireBackoff(pool, backoffTestHost)
	failingDial(pool, errDialTimeout)
	_, _ = pool.dial(backoffTestHost)

	_, err := pool.dial(backoffTestHost)
	if !errors.Is(err, errDialTimeout) || isHostKeyError(err) {
		t.Errorf("esperaba solo el timeout como causa, obtuve: %v", err)
	}
}

// Una conexión buena borra la causa junto con el backoff.
func TestDialSuccessForgetsCause(t *testing.T) {
	pool := newTestPool(t)
	failingDial(pool, errDialHostKey)
	_, _ = pool.dial(backoffTestHost)
	expireBackoff(pool, backoffTestHost)
	pool.dialTCP = func(string, string, *ssh.ClientConfig) (*ssh.Client, error) {
		return &ssh.Client{}, nil
	}
	if _, err := pool.dial(backoffTestHost); err != nil {
		t.Fatalf("el dial de recuperación falló: %v", err)
	}
	if e := pool.conns[backoffTestHost]; e.lastErr != nil || e.failures != 0 {
		t.Errorf("la recuperación debía olvidar el fallo: failures=%d lastErr=%v", e.failures, e.lastErr)
	}
}

// Quien espera el dial de otro también recibe el motivo. Si no, un sondeo que
// coincide con otra llamada al mismo router vería un fallo anónimo.
func TestDialFollowerGetsCause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pool := newTestPool(t)
		var dials atomic.Int32
		release := make(chan struct{})
		pool.dialTCP = func(string, string, *ssh.ClientConfig) (*ssh.Client, error) {
			dials.Add(1)
			<-release
			return nil, errDialHostKey
		}
		errs := make(chan error, 2)
		for range 2 {
			go func() {
				_, err := pool.dial(backoffTestHost)
				errs <- err
			}()
		}
		synctest.Wait() // una marca y la otra ya espera su resultado
		close(release)
		for range 2 {
			if err := <-errs; !isHostKeyError(err) {
				t.Errorf("esperaba la clave cambiada, obtuve: %v", err)
			}
		}
		if n := dials.Load(); n != 1 {
			t.Errorf("dials = %d, esperaba 1", n)
		}
	})
}

// Handshake real: la clave cambiada se rechaza también durante el backoff, y
// solo tras la confirmación del admin (RemoveHostKey) la siguiente llamada
// marca al momento y registra la nueva.
func TestRemoveHostKeyRedialsImmediately(t *testing.T) {
	addr, _, _ := startTwoHostKeySSHServer(t, "s3cret")
	host := addr.String()
	pool := newTestPool(t)
	pool.SetPassword(host, "root", "s3cret")
	_, oldPub := genTestKey(t)
	oldLine := knownhosts.Line([]string{knownhosts.Normalize(host)}, oldPub) + "\n"
	if err := os.WriteFile(pool.khPath, []byte(oldLine), 0o600); err != nil {
		t.Fatal(err)
	}

	for i := range 2 {
		if _, err := pool.dial(host); !isHostKeyError(err) {
			t.Fatalf("dial %d: esperaba la clave cambiada, obtuve: %v", i+1, err)
		}
	}
	if data, _ := os.ReadFile(pool.khPath); string(data) != oldLine {
		t.Fatalf("la clave nueva se registró sin confirmación: %s", data)
	}

	if err := pool.RemoveHostKey(host); err != nil {
		t.Fatal(err)
	}
	client, err := pool.dial(host)
	if err != nil {
		t.Fatalf("tras confirmar la clave el dial debía conectar sin esperar: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	data, _ := os.ReadFile(pool.khPath)
	if s := string(data); s == "" || strings.Contains(s, oldLine) {
		t.Fatalf("known_hosts debía quedar solo con la clave nueva: %q", s)
	}
}

// El backoff se guarda con la clave de poolKey: olvidar "host:22" también vale.
func TestRemoveHostKeyNormalizesDefaultPort(t *testing.T) {
	pool := newTestPool(t)
	dials := failingDial(pool, errDialHostKey)
	const addr = backoffTestHost + ":22"
	_, _ = pool.dial(addr)
	if err := pool.RemoveHostKey(addr); err != nil {
		t.Fatal(err)
	}
	_, _ = pool.dial(addr)
	if n := dials.Load(); n != 2 {
		t.Fatalf("dials = %d, esperaba 2: el backoff debía olvidarse", n)
	}
}

// Olvidar la clave de un router conectado no corta lo que esté ejecutando.
func TestRemoveHostKeyKeepsLiveConnection(t *testing.T) {
	pool := newTestPool(t)
	failingDial(pool, errDialTimeout) // que un fallo del test no salga a la red
	live := &ssh.Client{}
	pool.conns[backoffTestHost] = &sshConn{client: live}
	if err := pool.RemoveHostKey(backoffTestHost); err != nil {
		t.Fatal(err)
	}
	if got, err := pool.dial(backoffTestHost); err != nil || got != live {
		t.Fatalf("esperaba la conexión viva, obtuve %v (%v)", got, err)
	}
}

// Un dial que ya estaba en marcha cuando el admin confirma la clave o cambia
// la credencial usó datos viejos: su resultado, bueno o malo, no cuenta y se
// marca otra vez.
func TestDialRetriesWhenResetInFlight(t *testing.T) {
	stale, fresh := &ssh.Client{}, &ssh.Client{}
	cases := []struct {
		name        string
		firstClient *ssh.Client
		firstErr    error
		reset       func(*SSHPool) error
	}{
		{
			name:     "clave aceptada",
			firstErr: errDialHostKey,
			reset:    func(p *SSHPool) error { return p.RemoveHostKey(backoffTestHost) },
		},
		{
			name:        "credencial cambiada",
			firstClient: stale,
			reset: func(p *SSHPool) error {
				p.SetPassword(backoffTestHost, "admin", "s3cret")
				return nil
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			pool := newTestPool(t)
			var closed []*ssh.Client
			pool.closeClient = func(cl *ssh.Client) error {
				closed = append(closed, cl)
				return nil
			}
			dials := 0
			pool.dialTCP = func(string, string, *ssh.ClientConfig) (*ssh.Client, error) {
				dials++
				if dials > 1 {
					return fresh, nil
				}
				if err := c.reset(pool); err != nil {
					t.Error(err)
				}
				return c.firstClient, c.firstErr
			}
			got, err := pool.dial(backoffTestHost)
			if err != nil || got != fresh || dials != 2 {
				t.Fatalf("esperaba la conexión del segundo dial, obtuve %p (dials=%d, err=%v)", got, dials, err)
			}
			if c.firstClient != nil && (len(closed) != 1 || closed[0] != stale) {
				t.Errorf("la conexión del dial descartado debía cerrarse: %v", closed)
			}
		})
	}
}

// newBackoffLive monta un Live con un único router SSH sobre el pool dado.
func newBackoffLive(pool *SSHPool, cfg RouterConfig) *Live {
	l := NewLive(&config.Config{}, nil, nil, pool)
	l.usteerCheckedAt = time.Now() // sin la sonda SSH de usteer, que también marcaría
	l.SetRouters([]RouterConfig{cfg})
	return l
}

// pollStatus sondea una vez y devuelve el router tal como lo ve la UI.
func pollStatus(t *testing.T, l *Live) Router {
	t.Helper()
	ov, err := l.GetOverview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(ov.Routers) != 1 {
		t.Fatalf("routers = %d, esperaba 1", len(ov.Routers))
	}
	return ov.Routers[0]
}

// El estado del router se mantiene durante todo el backoff: una clave cambiada
// o una credencial rechazada no degeneran en "offline" ni en alerta crítica, y
// una caída de verdad sí se reporta y se avisa.
func TestRouterStatusHoldsDuringBackoff(t *testing.T) {
	cases := []struct {
		name          string
		dialErr       error
		wantStatus    string
		wantHostKey   bool
		wantNoAccess  bool
		offlineAlerts int
	}{
		{name: "clave de host cambiada", dialErr: errDialHostKey, wantStatus: "unreachable", wantHostKey: true},
		{name: "credencial rechazada", dialErr: errDialAuth, wantStatus: "unreachable", wantNoAccess: true},
		{name: "timeout", dialErr: errDialTimeout, wantStatus: "offline", offlineAlerts: 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			pool := newTestPool(t)
			dials := failingDial(pool, c.dialErr)
			l := newBackoffLive(pool, RouterConfig{ID: "ap", Name: "AP", Host: backoffTestHost, Type: "openwrt"})
			for i := range 4 {
				r := pollStatus(t, l)
				if r.Status != c.wantStatus || r.HostKeyChanged != c.wantHostKey || r.AccessMissing != c.wantNoAccess {
					t.Errorf("sondeo %d: status=%q hostKeyChanged=%v accessMissing=%v, esperaba %q/%v/%v",
						i+1, r.Status, r.HostKeyChanged, r.AccessMissing, c.wantStatus, c.wantHostKey, c.wantNoAccess)
				}
			}
			if n := dials.Load(); n != 1 {
				t.Fatalf("dials = %d, esperaba 1: los sondeos 2 a 4 debían caer en el backoff", n)
			}
			got := 0
			for _, ev := range l.AlertsEngine().List() {
				if ev.Type == alerts.TypeRouterOffline {
					got++
				}
			}
			if got != c.offlineAlerts {
				t.Errorf("alertas de offline = %d, esperaba %d", got, c.offlineAlerts)
			}
		})
	}
}

// Aceptar la clave desde la UI deja que el sondeo siguiente marque al momento,
// también con SSH en un puerto no estándar.
func TestAcceptHostKeyPollsImmediately(t *testing.T) {
	for name, port := range map[string]int{"puerto por defecto": 0, "puerto 2222": 2222} {
		t.Run(name, func(t *testing.T) {
			pool := newTestPool(t)
			dials := failingDial(pool, errDialHostKey)
			l := newBackoffLive(pool, RouterConfig{ID: "ap", Host: backoffTestHost, SSHPort: port, Type: "openwrt"})
			pollStatus(t, l)
			pollStatus(t, l)
			if n := dials.Load(); n != 1 {
				t.Fatalf("dials = %d antes de aceptar, esperaba 1", n)
			}

			if err := l.AcceptHostKey("ap"); err != nil {
				t.Fatal(err)
			}
			dials = failingDial(pool, errDialTimeout)
			r := pollStatus(t, l)
			if n := dials.Load(); n != 1 {
				t.Errorf("dials = %d tras aceptar, esperaba 1 inmediato", n)
			}
			if r.HostKeyChanged {
				t.Error("la clave ya aceptada sigue marcada como cambiada")
			}
		})
	}
}
