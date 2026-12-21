package httpapi_test

import "testing"

// #2444: la cadencia de sondeo por unidad viaja por la API de configuración.
// El contrato tiene un detalle que lo separa de snmp_poll_interval: aquí 0 es
// un valor VÁLIDO y significa "sigue la cadencia global", así que no puede
// rechazarse por estar fuera del rango 10-86400.
func TestConfigRoutersPollInterval(t *testing.T) {
	srv := makeTestServer(t)
	_, cookie, _ := loginCookie(t, srv.URL, "admin", "test123456")

	// Alta sin el ajuste: el campo queda ausente (0 = global, omitempty).
	res := doReq(t, "POST", srv.URL+"/api/config/routers", cookie,
		`{"name":"rt1","host":"192.168.8.10","type":"openwrt"}`)
	if res.StatusCode != 201 {
		t.Fatalf("POST router: %d", res.StatusCode)
	}
	router := readJSON(t, res)["router"].(map[string]any)
	if _, ok := router["poll_interval"]; ok {
		t.Fatalf("poll_interval tras alta debía estar ausente: %v", router)
	}

	// PUT fija media hora, que es el caso del enlace medido.
	res = doReq(t, "PUT", srv.URL+"/api/config/routers/rt1", cookie,
		`{"host":"192.168.8.10","poll_interval":1800}`)
	if res.StatusCode != 200 {
		t.Fatalf("PUT poll_interval: %d", res.StatusCode)
	}
	rt := readJSON(t, res)["router"].(map[string]any)
	if rt["poll_interval"] != float64(1800) {
		t.Fatalf("poll_interval tras PUT: %v", rt)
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
			found, _ = rm["poll_interval"].(float64)
		}
	}
	if found != 1800 {
		t.Fatalf("poll_interval persistido=%v, esperaba 1800", found)
	}

	// 0 deshace el ajuste y vuelve a la cadencia global: 200, campo ausente.
	// Esta es la diferencia con snmp_poll_interval, donde 0 se normaliza a 60.
	res = doReq(t, "PUT", srv.URL+"/api/config/routers/rt1", cookie,
		`{"host":"192.168.8.10","poll_interval":0}`)
	if res.StatusCode != 200 {
		t.Fatalf("PUT poll_interval reset: %d", res.StatusCode)
	}
	rt = readJSON(t, res)["router"].(map[string]any)
	if _, ok := rt["poll_interval"]; ok {
		t.Fatalf("poll_interval tras reset debía estar ausente: %v", rt)
	}

	// Por debajo del suelo: un sondeo SSH de una flota no termina en 5 s, así
	// que aceptarlo solo garantiza ticks solapados.
	res = doReq(t, "PUT", srv.URL+"/api/config/routers/rt1", cookie,
		`{"host":"192.168.8.10","poll_interval":5}`)
	if res.StatusCode != 400 {
		t.Fatalf("poll_interval=5: esperado 400, got %d", res.StatusCode)
	}

	// Y por encima del techo (un día).
	res = doReq(t, "PUT", srv.URL+"/api/config/routers/rt1", cookie,
		`{"host":"192.168.8.10","poll_interval":90000}`)
	if res.StatusCode != 400 {
		t.Fatalf("poll_interval=90000: esperado 400, got %d", res.StatusCode)
	}
}

// El alta también acepta la cadencia: un CPE medido se da de alta con su
// intervalo puesto, sin pasar un primer día sondeando a la cadencia global.
func TestConfigRoutersPollIntervalOnCreate(t *testing.T) {
	srv := makeTestServer(t)
	_, cookie, _ := loginCookie(t, srv.URL, "admin", "test123456")

	res := doReq(t, "POST", srv.URL+"/api/config/routers", cookie,
		`{"name":"cpe","host":"192.168.8.20","type":"openwrt","poll_interval":1800}`)
	if res.StatusCode != 201 {
		t.Fatalf("POST con poll_interval: %d", res.StatusCode)
	}
	router := readJSON(t, res)["router"].(map[string]any)
	if router["poll_interval"] != float64(1800) {
		t.Fatalf("poll_interval tras alta: %v", router)
	}

	// Y el alta valida el mismo rango que la edición: una cadencia de 5 s no
	// se cuela por la puerta de atrás.
	res = doReq(t, "POST", srv.URL+"/api/config/routers", cookie,
		`{"name":"cpe2","host":"192.168.8.21","type":"openwrt","poll_interval":5}`)
	if res.StatusCode != 400 {
		t.Fatalf("alta con poll_interval=5: esperado 400, got %d", res.StatusCode)
	}
}
