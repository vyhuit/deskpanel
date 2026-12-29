package control

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vyhuit/deskpanel/internal/app"
)

// fakeLoop answers every request like the main loop would.
func fakeLoop(t *testing.T) (chan app.ScreenReq, *bool) {
	reqs := make(chan app.ScreenReq)
	on := true
	go func() {
		for r := range reqs {
			if r.On != nil {
				on = *r.On
			}
			r.Reply <- app.ScreenState{On: on, PanelOK: true, Scene: "calm"}
		}
	}()
	t.Cleanup(func() { close(reqs) })
	return reqs, &on
}

func do(h http.Handler, method, remote, ct, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/screen", strings.NewReader(body))
	r.RemoteAddr = remote
	if ct != "" {
		r.Header.Set("Content-Type", ct)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestControl(t *testing.T) {
	reqs, on := fakeLoop(t)
	allow, err := ParseAllow([]string{"192.0.2.10", " 127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	h := Handler(reqs, allow)
	const remote = "192.0.2.10:51000"

	if w := do(h, "GET", remote, "", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"on":true`) {
		t.Fatalf("GET: %d %s", w.Code, w.Body)
	}
	if w := do(h, "GET", "192.168.1.20:4000", "", ""); w.Code != 403 {
		t.Fatalf("LAN caller: %d want 403", w.Code)
	}
	if w := do(h, "POST", remote, "application/x-www-form-urlencoded", `{"on":false}`); w.Code != 415 || !*on {
		t.Fatalf("form POST (CSRF): %d on=%v", w.Code, *on)
	}
	if w := do(h, "POST", remote, "application/json", `{}`); w.Code != 400 {
		t.Fatalf("missing field: %d want 400", w.Code)
	}
	if w := do(h, "PUT", remote, "application/json", `{"on":false}`); w.Code != 405 {
		t.Fatalf("PUT: %d want 405", w.Code)
	}
	if w := do(h, "POST", "127.0.0.1:9", "application/json", `{"on":false}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"on":false`) || *on {
		t.Fatalf("POST off: %d %s", w.Code, w.Body)
	}
}

func TestParseAllowRejectsGarbage(t *testing.T) {
	if _, err := ParseAllow([]string{"192.0.2.10", "nope"}); err == nil {
		t.Fatal("want error")
	}
}
