// rearmer_test.go — Fase 5: Rearmer compartido + Supervisor de
// auto-rearme. Casos: rearme completo (SSH ejecutado), supervisor solo
// rearma slugs con token + push expirado (nunca sin evidencia previa),
// cooldown largo del supervisor, alerta de fallo sin recuperación.
package rearmer_test

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gnacho/netpulse/agent/probe"
	"github.com/gnacho/netpulse/server-go/internal/adapters"
	"github.com/gnacho/netpulse/server-go/internal/alerts"
	"github.com/gnacho/netpulse/server-go/internal/db"
	"github.com/gnacho/netpulse/server-go/internal/rearmer"
	"github.com/gnacho/netpulse/server-go/internal/routerstore"
)

// fakeSSH registra los comandos ejecutados.
type fakeSSH struct {
	mu   sync.Mutex
	cmds []string
	fail bool // devolver error en Run (simula SSH caído)
}

func (f *fakeSSH) Run(host, cmd string, _ time.Duration) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return "", errors.New("ssh down")
	}
	f.cmds = append(f.cmds, host+":"+cmd)
	return "", nil
}

func (f *fakeSSH) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.cmds)
}

// fakeEngine captura las alertas emitidas.
type fakeEngine struct {
	mu  sync.Mutex
	evs []alerts.AlertEvent
}

func (f *fakeEngine) Emit(ev alerts.AlertEvent) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.evs = append(f.evs, ev)
	return true
}

func (f *fakeEngine) EmitOrUpdate(ev alerts.AlertEvent) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.evs {
		if f.evs[i].ID == ev.ID {
			f.evs[i] = ev
			return true
		}
	}
	f.evs = append(f.evs, ev)
	return true
}

func (f *fakeEngine) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.evs)
}

func (f *fakeEngine) events() []alerts.AlertEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]alerts.AlertEvent, len(f.evs))
	copy(out, f.evs)
	return out
}

// makeRearmEnv: db + registry con reloj controlable + router "patio" en la
// tabla routers + token registrado para el slug que se pase.
type rearmEnv struct {
	d      *db.DB
	reg    *adapters.AgentRegistry
	ssh    *fakeSSH
	engine *fakeEngine
	arm    *rearmer.Rearmer
	now    time.Time
	setNow func(time.Time)
}

func makeRearmEnv(t *testing.T, slugsConToken ...string) *rearmEnv {
	t.Helper()
	dataDir := t.TempDir()
	d, err := db.Open(dataDir)
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	if _, err := routerstore.AddRouter(d.DB, routerstore.AddInput{
		Name: "patio", Host: "192.168.1.4", Type: "openwrt",
	}); err != nil {
		t.Fatalf("AddRouter: %v", err)
	}
	for _, slug := range slugsConToken {
		if _, err := d.Exec("INSERT INTO kv (key, value) VALUES (?, ?)",
			rearmer.TokenPrefix+slug, "fakehash"); err != nil {
			t.Fatalf("token kv: %v", err)
		}
	}
	reg := adapters.NewAgentRegistry(90 * time.Second)
	base := time.Now()
	env := &rearmEnv{d: d, reg: reg, ssh: &fakeSSH{}, engine: &fakeEngine{}, now: base}
	env.setNow = func(t time.Time) { env.now = t }
	reg.SetClock(func() time.Time { return env.now })
	env.arm = rearmer.New(d.DB, reg, env.ssh, env.engine, 0)
	return env
}

// pushViejo simula un push del agente en el instante actual del reloj fake.
func (e *rearmEnv) pushViejo(slug string) {
	e.reg.Ingest(&probe.Payload{Router: slug, Ts: e.now.Unix(), Version: "2.3.0"})
}

// expira avanza el reloj fake más allá del TTL (90 s).
func (e *rearmEnv) expira(extra time.Duration) {
	e.setNow(e.now.Add(90*time.Second + extra))
}

func TestSupervisorRearmaAgenteExpirado(t *testing.T) {
	env := makeRearmEnv(t, "patio")
	env.pushViejo("patio")
	env.expira(time.Minute)

	// pollWait corto para no dormir el test; supervisor con cooldown largo.
	env.arm.SetPollWait(100 * time.Millisecond)
	sup := rearmer.NewSupervisor(env.arm, env.reg, env.d.DB, env.engine, time.Hour, time.Hour)
	sup.CheckOnce()

	// #630: el rearm nativo incluye el push de token si el restart no
	// recupera, así que son 2 comandos (restart + token push).
	if env.ssh.count() != 2 {
		t.Fatalf("quiero 2 comandos SSH de rearme (restart + token push), tuve %d", env.ssh.count())
	}
}

func TestSupervisorNoRearmaSinToken(t *testing.T) {
	env := makeRearmEnv(t) // sin tokens registrados
	env.pushViejo("patio")
	env.expira(time.Minute)

	env.arm.SetPollWait(100 * time.Millisecond)
	sup := rearmer.NewSupervisor(env.arm, env.reg, env.d.DB, env.engine, time.Hour, time.Hour)
	sup.CheckOnce()

	if env.ssh.count() != 0 {
		t.Fatalf("sin token no se rearma: tuve %d comandos", env.ssh.count())
	}
}

func TestSupervisorNoRearmaPushFresco(t *testing.T) {
	env := makeRearmEnv(t, "patio")
	env.pushViejo("patio") // push reciente: dentro del TTL

	env.arm.SetPollWait(100 * time.Millisecond)
	sup := rearmer.NewSupervisor(env.arm, env.reg, env.d.DB, env.engine, time.Hour, time.Hour)
	sup.CheckOnce()

	if env.ssh.count() != 0 {
		t.Fatalf("push fresco no se rearma: tuve %d comandos", env.ssh.count())
	}
}

func TestSupervisorNoRearmaSlugNuncaVisto(t *testing.T) {
	env := makeRearmEnv(t, "patio") // token sí, pero ningún push en la vida

	env.arm.SetPollWait(100 * time.Millisecond)
	sup := rearmer.NewSupervisor(env.arm, env.reg, env.d.DB, env.engine, time.Hour, time.Hour)
	sup.CheckOnce()

	if env.ssh.count() != 0 {
		t.Fatalf("slug sin push previo no se rearma: tuve %d comandos", env.ssh.count())
	}
}

// #1247: un slug registrado (push previo + token) cuyo router fue dado de
// baja de la tabla routers se omite del rearme de forma permanente, no
// solo un cooldown: el bug reintentaba SSH cada 30s para siempre. Si el
// router vuelve a existir, la supervisión retoma.
func TestSupervisorOmiteSlugSinFilaEnRouters(t *testing.T) {
	env := makeRearmEnv(t, "fantasma") // token registrado, pero SIN fila en routers
	env.pushViejo("fantasma")
	env.expira(time.Minute)

	env.arm.SetPollWait(50 * time.Millisecond)
	sup := rearmer.NewSupervisor(env.arm, env.reg, env.d.DB, env.engine, time.Hour, time.Hour)
	sup.CheckOnce()
	sup.CheckOnce() // segundo tick inmediato: el skip no depende del cooldown

	if env.ssh.count() != 0 {
		t.Fatalf("slug sin fila en routers no debe rearmarse: tuve %d comandos", env.ssh.count())
	}

	if _, err := routerstore.AddRouter(env.d.DB, routerstore.AddInput{
		Name: "fantasma", Host: "192.168.1.99", Type: "openwrt",
	}); err != nil {
		t.Fatalf("AddRouter fantasma: %v", err)
	}
	sup.CheckOnce()
	if env.ssh.count() == 0 {
		t.Fatal("con el router de vuelta en la tabla el rearme debe retomarse")
	}
}

func TestSupervisorCooldownLargo(t *testing.T) {
	env := makeRearmEnv(t, "patio")
	env.pushViejo("patio")
	env.expira(time.Minute)

	env.arm.SetPollWait(50 * time.Millisecond)
	sup := rearmer.NewSupervisor(env.arm, env.reg, env.d.DB, env.engine, time.Hour, time.Hour)
	sup.CheckOnce()
	sup.CheckOnce() // segundo tick inmediato: cooldown largo lo frena

	if env.ssh.count() != 2 {
		t.Fatalf("cooldown del supervisor: quiero 2 (rearm nativo), tuve %d", env.ssh.count())
	}
}

func TestSupervisorAlertaSinRecuperacion(t *testing.T) {
	env := makeRearmEnv(t, "patio")
	env.pushViejo("patio")
	env.expira(time.Minute)

	env.arm.SetPollWait(50 * time.Millisecond)
	sup := rearmer.NewSupervisor(env.arm, env.reg, env.d.DB, env.engine, time.Hour, time.Hour)
	sup.CheckOnce()

	if env.engine.count() == 0 {
		t.Fatalf("sin recuperación debe emitir alerta de fallo")
	}
}

// TestSupervisorConsolidaFallosRepetidos (#271): N reintentos fallidos del
// mismo slug → UNA sola alerta (mismo ID, actualizada), no N copias.
func TestSupervisorConsolidaFallosRepetidos(t *testing.T) {
	env := makeRearmEnv(t, "patio")
	env.pushViejo("patio")
	env.expira(time.Minute)

	// pollWait corto para no dormir; cooldowns cortos para poder reintentar
	// en el mismo test (en prod supervisor 600 s y Rearmer 60 s).
	env.arm.SetPollWait(50 * time.Millisecond)
	env.arm.SetCooldown(5 * time.Millisecond)
	sup := rearmer.NewSupervisor(env.arm, env.reg, env.d.DB, env.engine, time.Hour, 20*time.Millisecond)

	for i := 0; i < 3; i++ {
		sup.CheckOnce()
		time.Sleep(40 * time.Millisecond) // deja pasar el cooldown del slot
	}

	// #630: cada rearme nativo hace restart + token push (2), así que 3
	// intentos = 6 comandos SSH.
	if got := env.ssh.count(); got != 6 {
		t.Fatalf("quiero 6 reintentos SSH (3 × restart+token), tuve %d", got)
	}
	evs := env.engine.events()
	fails := []alerts.AlertEvent{}
	for _, ev := range evs {
		if ev.Title == "Auto-rearm without recovery on patio" {
			fails = append(fails, ev)
		}
	}
	if len(fails) != 1 {
		t.Fatalf("3 fallos debían consolidarse en 1 alerta de fallo, hay %d", len(fails))
	}
	if len(evs) > 0 && evs[0].Title == "Auto-rearm without recovery on patio" && evs[0].ID != fails[0].ID {
		t.Fatalf("el ID de la alerta consolidada debe ser el del primer fallo: %s", fails[0].ID)
	}
}

// TestSupervisorRecuperadoCierraIncidente (#271): al recuperarse el agente
// (vuelve a empujar) se cierra el incidente; un fallo posterior crea una
// alerta NUEVA (ID distinto), no actualiza la vieja.
func TestSupervisorRecuperadoCierraIncidente(t *testing.T) {
	env := makeRearmEnv(t, "patio")
	env.pushViejo("patio")
	env.expira(time.Minute)

	env.arm.SetPollWait(50 * time.Millisecond)
	env.arm.SetCooldown(5 * time.Millisecond)
	sup := rearmer.NewSupervisor(env.arm, env.reg, env.d.DB, env.engine, time.Hour, 20*time.Millisecond)

	// Incidente 1: fallo → 1 alerta.
	sup.CheckOnce()
	first := env.engine.events()
	if len(first) != 1 || first[0].Title != "Auto-rearm without recovery on patio" {
		t.Fatalf("incidente 1: quiero 1 alerta de fallo, hay %+v", first)
	}

	// El agente se recupera: vuelve a empujar (dentro del TTL).
	env.reg.Ingest(&probe.Payload{Router: "patio", Ts: env.now.Unix(), Version: "2.3.0"})
	sup.CheckOnce() // este tick ve el slug sano → cierra el incidente

	// Incidente 2: el agente vuelve a expirar y falla → alerta NUEVA.
	env.expira(time.Minute)
	time.Sleep(40 * time.Millisecond)
	sup.CheckOnce()

	evs := env.engine.events()
	fails := []alerts.AlertEvent{}
	for _, ev := range evs {
		if ev.Title == "Auto-rearm without recovery on patio" {
			fails = append(fails, ev)
		}
	}
	if len(fails) != 2 {
		t.Fatalf("dos incidentes → 2 alertas de fallo (una por incidente), hay %d", len(fails))
	}
	if fails[0].ID == fails[1].ID {
		t.Fatalf("incidentes distintos deben tener IDs distintos: %s == %s", fails[0].ID, fails[1].ID)
	}
}

func TestSupervisorRecuperadoSinAlertaFallo(t *testing.T) {
	env := makeRearmEnv(t, "patio")
	env.pushViejo("patio")
	env.expira(time.Minute)

	env.arm.SetPollWait(600 * time.Millisecond)
	sup := rearmer.NewSupervisor(env.arm, env.reg, env.d.DB, env.engine, time.Hour, time.Hour)
	// El agente "vuelve a empujar" durante la espera del rearme.
	go func() {
		time.Sleep(100 * time.Millisecond)
		env.reg.Ingest(&probe.Payload{Router: "patio", Ts: env.now.Unix(), Version: "2.3.0"})
	}()
	sup.CheckOnce()

	if env.ssh.count() != 1 {
		t.Fatalf("quiero 1 rearme, tuve %d", env.ssh.count())
	}
	// Recuperado: puede haber alerta de éxito (info) pero NUNCA de fallo.
	for _, ev := range env.engine.events() {
		if ev.Severity == "warn" {
			t.Fatalf("recuperado: no debe haber alerta de fallo (%s)", ev.Title)
		}
	}
}

func TestRearmerManualSigueFuncionando(t *testing.T) {
	// El Rearmer compartido responde igual que el handler original: 60 s de
	// cooldown manual.
	env := makeRearmEnv(t, "patio")
	env.arm.SetPollWait(50 * time.Millisecond)

	res, err := env.arm.Rearm("patio")
	if err != nil || !res.Restarted {
		t.Fatalf("rearme manual: %v %+v", err, res)
	}
	if _, err := env.arm.Rearm("patio"); err == nil {
		t.Fatalf("segundo rearme inmediato debe fallar por cooldown")
	}
	if _, err := env.arm.Rearm("noexiste"); err == nil {
		t.Fatalf("slug sin token debe dar ErrNoToken")
	}
}

// Un slug cuyo router es de tipo EXTERNO (managed-switch por beacon) no se
// rearmera: Rearm devuelve ErrExternalAgent (sin SSH) y el supervisor lo
// ignora (solo alerta el Dead Man's Switch, que vive en el adapter live).
func TestRearmExternalAgentRejected(t *testing.T) {
	env := makeRearmEnv(t, "switch16")
	// el env añade "patio" openwrt; añadir switch16 como managed-switch
	if _, err := routerstore.AddRouter(env.d.DB, routerstore.AddInput{
		Name: "switch16", Host: "192.168.1.6", Type: "managed-switch",
	}); err != nil {
		t.Fatalf("AddRouter switch16: %v", err)
	}
	if _, err := env.arm.Rearm("switch16"); !errors.Is(err, rearmer.ErrExternalAgent) {
		t.Fatalf("switch externo: got %v want ErrExternalAgent", err)
	}
	// El nativo "patio" sigue pasando (su error no debe ser ErrExternalAgent).
	_, err := env.arm.Rearm("patio")
	if errors.Is(err, rearmer.ErrExternalAgent) {
		t.Fatalf("patio (openwrt) no debe rechazarse como externo")
	}
}

// #630: si reiniciar el proceso no recupera el agente (posible 401 por token
// desincronizado), el Rearmer NOSCALA a un push de token en caliente para un
// agente nativo — segundo comando SSH con el TokenPushScript.
func TestRearmEscalaTokenPushSiNoRecupera(t *testing.T) {
	env := makeRearmEnv(t, "patio")
	env.arm.SetPollWait(50 * time.Millisecond)

	res, err := env.arm.Rearm("patio")
	if err != nil {
		t.Fatalf("rearm: %v", err)
	}
	if !res.Restarted {
		t.Fatalf("esperaba restart: %+v", res)
	}
	if env.ssh.count() != 2 {
		t.Fatalf("quiero 2 comandos SSH (restart + token push), tuve %d", env.ssh.count())
	}
	if !strings.Contains(env.ssh.cmds[1], "NETPULSE_TOKEN=") || !strings.Contains(env.ssh.cmds[1], `"$INIT" restart`) {
		t.Fatalf("el segundo SSH debe ser el TokenPushScript: %q", env.ssh.cmds[1])
	}
	// El token rotó (intento de arreglar el 401): el hash ya no es el fakehash.
	var stored string
	if err := env.d.QueryRow("SELECT value FROM kv WHERE key = ?", rearmer.TokenPrefix+"patio").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == "fakehash" || len(stored) != 64 {
		t.Fatalf("token no rotado tras la escalada: %q", stored)
	}
}

// #630: si el SSH del reinstall falla, la rotación es ATÓMICA — el hash del
// token en kv se restaura al previo (rollback), así el agente no se queda
// empujando un token que el servidor ya no acepta.
func TestReinstallRotaAtomicYRollbackSiSSHFalla(t *testing.T) {
	env := makeRearmEnv(t, "patio")
	env.ssh.fail = true

	if _, err := env.arm.Reinstall("patio", "http://192.168.1.226:3000"); err == nil {
		t.Fatal("esperaba error de SSH")
	}
	var stored string
	if err := env.d.QueryRow("SELECT value FROM kv WHERE key = ?", rearmer.TokenPrefix+"patio").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != "fakehash" {
		t.Fatalf("rollback esperado al hash previo, got %q", stored)
	}
}

// #457: Reinstall directo — rota el token, ejecuta el script canónico con
// la PUBLIC_URL y espera el push de vuelta.
func TestReinstallInstalaYRecupera(t *testing.T) {
	env := makeRearmEnv(t, "patio")
	env.pushViejo("patio")
	env.expira(time.Minute)
	env.arm.SetPollWait(200 * time.Millisecond)

	// Push nuevo poco después de "instalar" para que waitForPush lo vea.
	go func() {
		time.Sleep(60 * time.Millisecond)
		env.setNow(env.now.Add(2 * time.Second))
		env.pushViejo("patio")
	}()

	res, err := env.arm.Reinstall("patio", "http://192.168.1.226:3000")
	if err != nil {
		t.Fatalf("Reinstall: %v", err)
	}
	if !res.Restarted || !res.Recovered {
		t.Fatalf("esperaba reinstalado+recuperado: %+v", res)
	}
	if env.ssh.count() != 1 {
		t.Fatalf("quiero 1 comando SSH, tuve %d", env.ssh.count())
	}
	cmd := env.ssh.cmds[0]
	if !strings.Contains(cmd, `SERVER="http://192.168.1.226:3000"`) || !strings.Contains(cmd, "api/agents/$SLUG/binary") {
		t.Error("el script no descarga de la PUBLIC_URL indicada")
	}
	if !strings.Contains(cmd, "selfheal_binary") {
		t.Error("el script no instala el init con self-heal")
	}
	// El token rotó: el hash en kv ya no es el fakehash original.
	var stored string
	if err := env.d.QueryRow("SELECT value FROM kv WHERE key = ?", rearmer.TokenPrefix+"patio").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == "fakehash" || len(stored) != 64 {
		t.Fatalf("token no rotado: %q", stored)
	}
}

// #457: el supervisor escala a reinstall cuando el rearme no recupera, y el
// slot de 1 h evita martillear en pasadas consecutivas.
func TestSupervisorEscalaAReinstall(t *testing.T) {
	env := makeRearmEnv(t, "patio")
	env.pushViejo("patio")
	env.expira(time.Minute)
	env.arm.SetPollWait(100 * time.Millisecond)

	sup := rearmer.NewSupervisor(env.arm, env.reg, env.d.DB, env.engine, time.Hour, time.Hour)
	sup.EnableReinstall("http://192.168.1.226:3000", time.Hour)
	sup.CheckOnce()

	// #630: la cadena de escalado es restart → token push → reinstall, así
	// que si nada recupera hay 3 comandos SSH.
	if env.ssh.count() != 3 {
		t.Fatalf("quiero 3 comandos SSH (rearm + token push + reinstall), tuve %d", env.ssh.count())
	}
	if !strings.Contains(env.ssh.cmds[1], "NETPULSE_TOKEN=") {
		t.Error("el segundo comando debe ser el push de token en caliente")
	}
	if !strings.Contains(env.ssh.cmds[2], "selfheal_binary") {
		t.Error("el tercer comando debería ser la reinstalación completa")
	}

	// Segunda pasada inmediata: slots ocupados → sin más comandos.
	sup.CheckOnce()
	if env.ssh.count() != 3 {
		t.Fatalf("los slots deberían frenar la segunda pasada: %d comandos", env.ssh.count())
	}
}

// Sin escalado activo, el rearme fallido se queda en rearm (comportamiento
// histórico preservado).
func TestSupervisorSinEscaladoQuedaEnRearm(t *testing.T) {
	env := makeRearmEnv(t, "patio")
	env.pushViejo("patio")
	env.expira(time.Minute)
	env.arm.SetPollWait(100 * time.Millisecond)

	sup := rearmer.NewSupervisor(env.arm, env.reg, env.d.DB, env.engine, time.Hour, time.Hour)
	sup.CheckOnce()
	// #630: el rearm nativo ahora incluye el push de token si el restart no
	// recupera, así que sin escalado activo hay 2 comandos (restart + token).
	if env.ssh.count() != 2 {
		t.Fatalf("sin escalado quiero rearm + token push, tuve %d", env.ssh.count())
	}
}

// pushNetgrip simula un push de un agente embebido en NetGrip (kind netgrip).
func (e *rearmEnv) pushNetgrip(slug string) {
	e.reg.Ingest(&probe.Payload{Router: slug, Ts: e.now.Unix(), Version: "0.70.0", Kind: "netgrip"})
}

// TestRearmNetgripStaleUsaCmdNetgrip (#569, #2208): un agente NetGrip STALE
// (sin push reciente) se rearma reiniciando el servicio netgrip del router (no
// el netpulse-agent, que no existe en ese escenario). Si el push no vuelve, la
// rotación de token va al env DEL PANEL (/etc/netgrip/netpulse.env), que es el
// que su agente embebido lee; antes se saltaba y el panel quedaba en 401.
func TestRearmNetgripStaleUsaCmdNetgrip(t *testing.T) {
	env := makeRearmEnv(t, "patio")
	env.pushNetgrip("patio")
	env.expira(time.Minute)
	env.arm.SetPollWait(100 * time.Millisecond)

	res, err := env.arm.Rearm("patio")
	if err != nil {
		t.Fatalf("rearm netgrip stale: %v", err)
	}
	if !res.Restarted {
		t.Fatalf("rearm netgrip stale: Restarted=false %+v", res)
	}
	if env.ssh.count() != 2 {
		t.Fatalf("quiero 2 comandos SSH (restart + rotación), tuve %d: %v", env.ssh.count(), env.ssh.cmds)
	}
	cmd := env.ssh.cmds[0]
	if !strings.Contains(cmd, "/etc/init.d/netgrip") {
		t.Fatalf("el rearm netgrip debe reiniciar el servicio netgrip, cmd=%q", cmd)
	}
	if strings.Contains(cmd, "netpulse-agent") {
		t.Fatalf("el rearm netgrip NO debe tocar netpulse-agent, cmd=%q", cmd)
	}
	rot := env.ssh.cmds[1]
	if !strings.Contains(rot, "ENV_FILE=/etc/netgrip/netpulse.env") {
		t.Fatalf("la rotación de un NetGrip debe escribir el env del panel, cmd=%q", rot)
	}
	if strings.Contains(rot, "/etc/config/netpulse-agent") {
		t.Fatalf("la rotación de un NetGrip no debe tocar la config del agente nativo, cmd=%q", rot)
	}
}

// TestRearmNetgripFreshRechazado (#569): un NetGrip FRESH (empujando) no
// tiene nada que rearmar: se sigue rechazando con ErrNetgripAgent (el panel
// está vivo; rearmarlo reiniciaría el servicio sin necesidad).
func TestRearmNetgripFreshRechazado(t *testing.T) {
	env := makeRearmEnv(t, "patio")
	env.pushNetgrip("patio") // push reciente: dentro del TTL

	res, err := env.arm.Rearm("patio")
	if !errors.Is(err, rearmer.ErrNetgripAgent) {
		t.Fatalf("netgrip fresh: quiero ErrNetgripAgent, tuve %v (%+v)", err, res)
	}
	if env.ssh.count() != 0 {
		t.Fatalf("netgrip fresh no debe ejecutar SSH, tuve %d", env.ssh.count())
	}
}

// TestSupervisorAlertaConMotivoDelRechazo (#2211): si el servidor está
// rechazando los pushes, la alerta dice por qué. El caso stale_payload dejó
// de rearmar con #2238 y tiene su propio test; aquí se usa unauthorized, que
// sí pasa por el rearme y por la descripción con motivo y pista.
func TestSupervisorAlertaConMotivoDelRechazo(t *testing.T) {
	env := makeRearmEnv(t, "patio")
	env.pushViejo("patio")
	env.expira(time.Minute)
	env.arm.SetPollWait(50 * time.Millisecond)
	if _, err := env.d.Exec("INSERT INTO kv (key, value) VALUES (?, ?)",
		"agent.reject_reason.patio", "unauthorized"); err != nil {
		t.Fatalf("kv motivo: %v", err)
	}

	sup := rearmer.NewSupervisor(env.arm, env.reg, env.d.DB, env.engine, time.Hour, time.Hour)
	sup.CheckOnce()

	for _, ev := range env.engine.events() {
		if ev.Title != "Auto-rearm without recovery on patio" {
			continue
		}
		if !strings.Contains(ev.Description, "unauthorized") || !strings.Contains(ev.Description, "token") {
			t.Fatalf("la alerta debe citar el motivo y la pista, fue: %q", ev.Description)
		}
		return
	}
	t.Fatalf("no se emitió la alerta de fallo, eventos: %d", env.engine.count())
}

// #2238: un push rechazado por el reloj no se arregla reiniciando el
// servicio ni rotando el token. El supervisor no toca el router y deja una
// alerta que cita el reloj; la segunda pasada no repite nada.
func TestSupervisorNoRearmaSiElRechazoEsStalePayload(t *testing.T) {
	env := makeRearmEnv(t, "patio")
	env.pushViejo("patio")
	env.expira(time.Minute)
	if _, err := env.d.Exec("INSERT INTO kv (key, value) VALUES (?, ?)",
		"agent.reject_reason.patio", "stale_payload"); err != nil {
		t.Fatalf("reject kv: %v", err)
	}

	env.arm.SetPollWait(100 * time.Millisecond)
	sup := rearmer.NewSupervisor(env.arm, env.reg, env.d.DB, env.engine, time.Hour, time.Hour)
	sup.CheckOnce()

	if env.ssh.count() != 0 {
		t.Fatalf("stale_payload no debe rearmar: tuve %d comandos SSH", env.ssh.count())
	}
	if env.engine.count() != 1 {
		t.Fatalf("quiero una alerta de fallo, tuve %d", env.engine.count())
	}
	ev := env.engine.events()[0]
	if ev.Title != "Agent pushes rejected on patio" {
		t.Fatalf("título inesperado: %q", ev.Title)
	}
	if !strings.Contains(ev.Description, "clock") || !strings.Contains(ev.Description, "not rearming") {
		t.Fatalf("la alerta debe citar el reloj y que no se rearma: %q", ev.Description)
	}

	sup.CheckOnce()
	if env.ssh.count() != 0 || env.engine.count() != 1 {
		t.Fatalf("segunda pasada: ssh=%d alertas=%d", env.ssh.count(), env.engine.count())
	}
}
