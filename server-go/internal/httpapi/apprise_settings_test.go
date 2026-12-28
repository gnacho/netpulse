package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAppriseSavedDestination(t *testing.T) {
	const path = "/api/settings/apprise"
	const key = "private-test-key"
	delivered := make(chan map[string]any, 2)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if r.Method != http.MethodPost || r.URL.Path != "/notify/"+key || json.NewDecoder(r.Body).Decode(&payload) != nil || payload["body"] == "" || payload["body"] == nil {
			http.Error(w, "bad notification", http.StatusBadRequest)
			return
		}
		delivered <- payload
		w.WriteHeader(http.StatusOK)
	}))
	defer receiver.Close()
	srv := makeTestServer(t)
	_, cookie, _ := loginCookie(t, srv.URL, "admin", "test123456")
	request := func(method, route, data string, want int) map[string]any {
		t.Helper()
		r, body := wanSpeedRequest(t, method, srv.URL, route, cookie, data)
		if r.StatusCode != want || strings.Contains(fmt.Sprint(body), key) {
			t.Fatalf("%s %s: status %d, want %d with no configuration key in response", method, route, r.StatusCode, want)
		}
		return body
	}
	for _, route := range []struct{ method, url string }{{"GET", path}, {"PUT", path}, {"POST", path + "/test"}} {
		r, _ := wanSpeedRequest(t, route.method, srv.URL, route.url, "", "")
		if r.StatusCode != http.StatusUnauthorized {
			t.Fatalf("anonymous %s %s: status %d", route.method, route.url, r.StatusCode)
		}
	}
	request("PUT", path, fmt.Sprintf(`{"url":%q,"tag":"admin","enabled":true}`, receiver.URL+"/notify/"+key), 200)
	if cfg := request("GET", path, "", 200); cfg["urlSet"] != true || cfg["tag"] != "admin" || cfg["urgentOnly"] != true {
		t.Fatal("saved channel metadata did not match")
	}
	checkDelivery := func(tag any) {
		t.Helper()
		request("POST", path+"/test", "{}", 200)
		select {
		case got := <-delivered:
			if got["tag"] != tag {
				t.Fatalf("test notification tag = %v, want %v", got["tag"], tag)
			}
		default:
			t.Fatal("successful test did not deliver a notification")
		}
	}
	checkDelivery("admin")
	request("PUT", path, `{"url":"  ","tag":"","urgentOnly":false}`, 200)
	checkDelivery(nil)
	request("PUT", "/api/settings/integrations", `{"apprise":false}`, 200)
	if cfg := request("GET", path, "", 200); cfg["enabled"] != false || cfg["urlSet"] != true || cfg["urgentOnly"] != false {
		t.Fatal("disabling delivery should preserve the destination and urgency setting")
	}
	request("POST", path+"/test", "{}", 400)
	request("PUT", path, `{"clear":true}`, 200)
	if cfg := request("GET", path, "", 200); cfg["urlSet"] != false || cfg["enabled"] != false {
		t.Fatal("clearing the channel should remove the destination and disable delivery")
	}
}
