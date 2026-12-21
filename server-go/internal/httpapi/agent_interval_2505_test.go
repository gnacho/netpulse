package httpapi_test

import "testing"

// #2505: la cadencia de push del agente viaja por la API de configuración. La
// columna existía desde #1476 y el reinstalador ya la leía, pero no había forma
// de escribirla: el `routerInput` no tenía el campo, así que un PUT con
// agent_interval se descartaba en silencio y el único valor que mandaba era el
// NETPULSE_INTERVAL escrito al instalar el agente.
//
// El contrato es el de poll_interval (#2444) y no el de snmp_poll_interval: 0 es
// un valor VÁLIDO y significa "usa el default del binario", así que no puede
// rechazarse por caer fuera del rango 10-86400 ni normalizarse a otra cosa.
func TestConfigRoutersAgentInterval(t *testing.T) {
	srv := makeTestServer(t)
	_, cookie, _ := loginCookie(t, srv.URL, "admin", "test123456")

	// Alta sin el ajuste: el campo queda ausente (0 = default del agente).
	res := doReq(t, "POST", srv.URL+"/api/config/routers", cookie,
		`{"name":"rt1","host":"192.168.8.10","type":"openwrt"}`)
	if res.StatusCode != 201 {
		t.Fatalf("POST router: %d", res.StatusCode)
	}
	router := readJSON(t, res)["router"].(map[string]any)
	if _, ok := router["agent_interval"]; ok {
		t.Fatalf("agent_interval tras alta debía estar ausente: %v", router)
	}

	// PUT fija cinco minutos, que es el caso del enlace medido: el agente
	// empuja 288 veces al día en lugar de 2.880.
	res = doReq(t, "PUT", srv.URL+"/api/config/routers/rt1", cookie,
		`{"host":"192.168.8.10","agent_interval":300}`)
	if res.StatusCode != 200 {
		t.Fatalf("PUT agent_interval: %d", res.StatusCode)
	}
	body := readJSON(t, res)
	rt := body["router"].(map[string]any)
	if rt["agent_interval"] != float64(300) {
		t.Fatalf("agent_interval tras PUT: %v", rt)
	}

	// Y persiste en el listado, que es de donde sale la pantalla de Ajustes.
	res = doReq(t, "GET", srv.URL+"/api/config/routers", cookie, "")
	if res.StatusCode != 200 {
		t.Fatalf("GET routers: %d", res.StatusCode)
	}
	var found float64 = -1
	for _, r := range readJSON(t, res)["routers"].([]any) {
		rm := r.(map[string]any)
		if rm["id"] == "rt1" {
			found, _ = rm["agent_interval"].(float64)
		}
	}
	if found != 300 {
		t.Fatalf("agent_interval persistido=%v, esperaba 300", found)
	}

	// 0 deshace el ajuste y devuelve al default del binario: 200, campo
	// ausente. Esta es la diferencia con snmp_poll_interval, donde 0 se
	// normaliza a 60.
	res = doReq(t, "PUT", srv.URL+"/api/config/routers/rt1", cookie,
		`{"host":"192.168.8.10","agent_interval":0}`)
	if res.StatusCode != 200 {
		t.Fatalf("PUT agent_interval reset: %d", res.StatusCode)
	}
	rt = readJSON(t, res)["router"].(map[string]any)
	if _, ok := rt["agent_interval"]; ok {
		t.Fatalf("agent_interval tras reset debía estar ausente: %v", rt)
	}

	// Por debajo del suelo: el agente empujaría más veces de las que el
	// servidor agrega, que es lo contrario de lo que se le pide.
	res = doReq(t, "PUT", srv.URL+"/api/config/routers/rt1", cookie,
		`{"host":"192.168.8.10","agent_interval":5}`)
	if res.StatusCode != 400 {
		t.Fatalf("agent_interval=5: esperado 400, got %d", res.StatusCode)
	}

	// Y por encima del techo (un día).
	res = doReq(t, "PUT", srv.URL+"/api/config/routers/rt1", cookie,
		`{"host":"192.168.8.10","agent_interval":90000}`)
	if res.StatusCode != 400 {
		t.Fatalf("agent_interval=90000: esperado 400, got %d", res.StatusCode)
	}
}

// La cadencia guardada no llega al agente hasta que se le reinstala, porque
// viaja en el env que escribe el instalador. Guardarla sin más dejaría
// exactamente el ajuste que la issue prohíbe: uno que se guarda, se muestra y no
// hace nada. Por eso la respuesta del PUT dice cuándo hay que reinstalar.
func TestConfigRoutersAgentIntervalAsksForReinstall(t *testing.T) {
	srv := makeTestServer(t)
	_, cookie, _ := loginCookie(t, srv.URL, "admin", "test123456")

	res := doReq(t, "POST", srv.URL+"/api/config/routers", cookie,
		`{"name":"rt1","host":"192.168.8.10","type":"openwrt"}`)
	if res.StatusCode != 201 {
		t.Fatalf("POST router: %d", res.StatusCode)
	}

	// Cambiarla lo pide.
	res = doReq(t, "PUT", srv.URL+"/api/config/routers/rt1", cookie,
		`{"host":"192.168.8.10","agent_interval":300}`)
	if res.StatusCode != 200 {
		t.Fatalf("PUT agent_interval: %d", res.StatusCode)
	}
	if got := readJSON(t, res)["agent_reinstall_required"]; got != true {
		t.Fatalf("agent_reinstall_required tras cambiar la cadencia: %v", got)
	}

	// Guardar el MISMO número no lo pide: el formulario de Ajustes manda todos
	// sus campos en cada guardado, así que tocar el nombre de la unidad no
	// puede disparar una reinstalación por SSH.
	res = doReq(t, "PUT", srv.URL+"/api/config/routers/rt1", cookie,
		`{"name":"otro nombre","host":"192.168.8.10","agent_interval":300}`)
	if res.StatusCode != 200 {
		t.Fatalf("PUT sin cambio de cadencia: %d", res.StatusCode)
	}
	if got := readJSON(t, res)["agent_reinstall_required"]; got != nil {
		t.Fatalf("agent_reinstall_required sin cambiar la cadencia: %v", got)
	}

	// Y un PUT que no menciona el campo tampoco, aunque haya una cadencia
	// propia guardada.
	res = doReq(t, "PUT", srv.URL+"/api/config/routers/rt1", cookie,
		`{"host":"192.168.8.10"}`)
	if res.StatusCode != 200 {
		t.Fatalf("PUT sin el campo: %d", res.StatusCode)
	}
	if got := readJSON(t, res)["agent_reinstall_required"]; got != nil {
		t.Fatalf("agent_reinstall_required sin mencionar el campo: %v", got)
	}
}

// Un dispositivo que no corre el binario netpulse-agent no se reinstala por
// esta vía: un managed-switch o un scraper external es otra cosa, y pedir su
// reinstalación sería ofrecer un botón que solo puede fallar.
func TestConfigRoutersAgentIntervalSkipsNonAgents(t *testing.T) {
	srv := makeTestServer(t)
	_, cookie, _ := loginCookie(t, srv.URL, "admin", "test123456")

	res := doReq(t, "POST", srv.URL+"/api/config/routers", cookie,
		`{"name":"sw1","host":"192.168.8.30","type":"managed-switch"}`)
	if res.StatusCode != 201 {
		t.Fatalf("POST managed-switch: %d", res.StatusCode)
	}

	res = doReq(t, "PUT", srv.URL+"/api/config/routers/sw1", cookie,
		`{"host":"192.168.8.30","agent_interval":300}`)
	if res.StatusCode != 200 {
		t.Fatalf("PUT agent_interval en managed-switch: %d", res.StatusCode)
	}
	body := readJSON(t, res)
	// El valor se guarda igual - la columna es suya y el día que ese tipo
	// cambie no hay que migrar nada - pero no se promete una reinstalación.
	if rt := body["router"].(map[string]any); rt["agent_interval"] != float64(300) {
		t.Fatalf("agent_interval en managed-switch: %v", rt)
	}
	if got := body["agent_reinstall_required"]; got != nil {
		t.Fatalf("agent_reinstall_required en un dispositivo sin binario: %v", got)
	}
}

// El alta también acepta la cadencia: un CPE medido se instala ya con su
// intervalo, en lugar de empujar cada 30 s hasta que alguien lo edite y lo
// reinstale.
func TestConfigRoutersAgentIntervalOnCreate(t *testing.T) {
	srv := makeTestServer(t)
	_, cookie, _ := loginCookie(t, srv.URL, "admin", "test123456")

	res := doReq(t, "POST", srv.URL+"/api/config/routers", cookie,
		`{"name":"cpe","host":"192.168.8.20","type":"openwrt","agent_interval":300}`)
	if res.StatusCode != 201 {
		t.Fatalf("POST con agent_interval: %d", res.StatusCode)
	}
	router := readJSON(t, res)["router"].(map[string]any)
	if router["agent_interval"] != float64(300) {
		t.Fatalf("agent_interval tras alta: %v", router)
	}

	// Y el alta valida el mismo rango que la edición.
	res = doReq(t, "POST", srv.URL+"/api/config/routers", cookie,
		`{"name":"cpe2","host":"192.168.8.21","type":"openwrt","agent_interval":5}`)
	if res.StatusCode != 400 {
		t.Fatalf("alta con agent_interval=5: esperado 400, got %d", res.StatusCode)
	}
}
