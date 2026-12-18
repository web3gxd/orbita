package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPanelAuth(t *testing.T) {
	pin = strings.Repeat("3", 10)
	secret = []byte(strings.Repeat("x", 32))
	apiToken = strings.Repeat("a", 64)
	for _, tc := range []struct {
		path, origin, key, body string
		status                  int
	}{
		{"/state", "https://speaker", "", "{}", 401},
		{"/state", "https://other", "", "{}", 403},
		{"/action", "", "Bearer invalid", "{}", 403},
		{"/action", "", "Bearer " + apiToken, `{"a":"unknown"}`, 409},
		{"/login", "https://speaker", "", `{"v":"bad"}`, 401},
		{"/login", "https://speaker", "", `{"v":"` + pin + `"}`, 200},
	} {
		r := httptest.NewRequest("POST", "https://speaker"+tc.path, strings.NewReader(tc.body))
		r.RemoteAddr = "127.0.0.1:1000"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("Authorization", tc.key)
		w := httptest.NewRecorder()
		serve(w, r)
		if w.Code != tc.status {
			t.Fatalf("%s: %d", tc.path, w.Code)
		}
		if tc.status == 200 {
			c := w.Result().Cookies()[0]
			if !c.Secure || !c.HttpOnly {
				t.Fatal("unsafe cookie")
			}
			r.AddCookie(c)
			if !valid(r) {
				t.Fatal("login failed")
			}
		}
	}
}
