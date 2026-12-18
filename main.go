package main

import (
	"context"
	"crypto/hmac"

	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

//go:embed index.html
var page []byte

//go:embed assets/*.webp
var images embed.FS

var profile struct {
	Name         string
	Models       map[string]string
	WebModels    map[string]string
	Backup       map[string]string
	BridgeConfig string
	Air          map[string]string
	HA           string
}
var apiToken string

const root = "/data/opt/alice-panel/"
const g = "/data/opt/alisa-standalone/"
const b = "/data/opt/quasar-bridge/"
const cli = "/data/opt/alisa-cli/"
const bridge = "/etc/init.d/S98quasarbridge"

type M = map[string]any

func read(path string) string { p, _ := os.ReadFile(path); return strings.TrimSpace(string(p)) }
func write(path string, data []byte) error {
	f, e := os.CreateTemp(path[:strings.LastIndex(path, "/")+1], ".panel-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(data)
	if err := f.Close(); err != nil {
		return err
	}
	if e != nil {
		return e
	}
	return os.Rename(f.Name(), path)
}
func run(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = time.Second
	return cmd.Output()
}
func native(a, v string) error {
	args := []string{a, g + "state"}
	if v != "" {
		args = append(args, v)
	}
	_, e := run(g+"bin/alisa-standalone", args...)
	return e
}
func member(list, v string) bool {
	return v != "" && !strings.ContainsAny(v, " \t\r\n") && strings.Contains(" "+list+" ", " "+v+" ")
}

var mut sync.Mutex

func action(a, v string) error {
	mut.Lock()
	defer mut.Unlock()
	bad := fmt.Errorf("Недоступная команда")
	switch a {
	case "open", "close", "new", "previous":
		return native(a, "")
	case "voice":
		if member("breeze cove ember fathom glimmer juniper maple orbit vale", v) {
			return native(a, v)
		}
	case "led":
		if !member("rainbow blue green red white purple pulse-red pulse-blue pulse-green pulse-white pulse-purple off", v) {
			return bad
		}
		env, scope := g+"runtime.env", g+"led-scope"
		orig, e := os.ReadFile(env)
		if e != nil {
			return e
		}
		old := read(scope)
		lines := strings.Split(string(orig), "\n")
		found := false
		for i, l := range lines {
			if strings.HasPrefix(l, "export ALISA_LED_STYLE=") {
				lines[i] = "export ALISA_LED_STYLE=" + v
				found = true
			}
		}
		if !found || len(strings.Fields(old)) != 2 {
			return bad
		}
		if err := write(env, []byte(strings.Join(lines, "\n"))); err != nil {
			return err
		}
		e = write(scope, []byte(strings.Fields(old)[0]+" "+v+"\n"))
		if e == nil {
			e = native("led", v)
		}
		if e != nil {
			write(env, orig)
			write(scope, []byte(old+"\n"))
		}
		return e
	case "client":
		if v == "start" && status()["phase"] == "stopped" {
			_, e := run(g+"run.sh", "start")
			return e
		}
		return bad
	case "boot":
		if v == "on" {
			return write(cli+"native-autostart", []byte("enabled\n"))
		}
		if v == "off" {
			return os.Remove(cli + "native-autostart")
		}
	case "model", "web", "restart":
		if phase := status()["phase"]; phase != "idle" && phase != "stopped" {
			return fmt.Errorf("Сначала закрой голосовой чат")
		}
		if len(profile.Models) == 0 {
			return bad
		}
		path := b + profile.BridgeConfig
		data, e := os.ReadFile(path)
		if e != nil {
			return e
		}
		var cfg M
		if json.Unmarshal(data, &cfg) != nil {
			return bad
		}
		tools, ok := cfg["assistant_tools"].(M)
		if !ok {
			return bad
		}
		if a == "model" {
			if profile.Models[v] == "" {
				return bad
			}
			cfg["llm_model"] = v
		}
		if a == "web" {
			if !member("on off", v) || profile.WebModels[fmt.Sprint(cfg["llm_model"])] == "" {
				return bad
			}
			tools["web"] = v == "on"
		}
		if a != "restart" {
			next, e := json.MarshalIndent(cfg, "", "  ")
			if e != nil {
				return e
			}
			if e = write(root+"previous.json", data); e != nil {
				return e
			}
			if e = write(path, next); e != nil {
				return e
			}
		}
		if restart() {
			return nil
		}
		if a != "restart" {
			if write(path, data) == nil && restart() {
				return fmt.Errorf("Вернул прежнюю конфигурацию")
			}
		}
		return fmt.Errorf("Проверь Bridge")
	}
	return bad
}
func restart() bool {
	if _, e := run(bridge, "restart"); e != nil {
		return false
	}
	for i := 0; i < 8; i++ {
		time.Sleep(500 * time.Millisecond)
		if health()["status"] == "ok" {
			return true
		}
	}
	return false
}

var pin string
var secret []byte
var authMu sync.Mutex
var failures int
var blocked time.Time

func signed(s string) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(s))
	return hex.EncodeToString(mac.Sum(nil))
}
func valid(r *http.Request) bool {
	c, e := r.Cookie("__Host-mini")
	if e != nil {
		return false
	}
	fields := strings.Split(c.Value, ".")
	if len(fields) != 2 {
		return false
	}
	exp, err := time.Parse("20060102150405", fields[0])
	return err == nil && time.Now().Before(exp) && hmac.Equal([]byte(fields[1]), []byte(signed(fields[0])))
}
func serve(w http.ResponseWriter, r *http.Request) {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsPrivate() && !ip.IsLoopback() {
		w.WriteHeader(403)
		return
	}
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	if r.URL.Path == "/" && r.Method == "GET" {
		h.Set("Content-Type", "text/html; charset=utf-8")
		w.Write(page)
		return
	}
	if r.URL.Path == "/assets/mini.webp" || r.URL.Path == "/assets/planet.webp" {
		raw, _ := images.ReadFile(r.URL.Path[1:])
		h.Set("Content-Type", "image/webp")
		w.Write(raw)
		return
	}
	api := len(apiToken) == 64 && (r.URL.Path == "/state" || r.URL.Path == "/action") && hmac.Equal([]byte(r.Header.Get("Authorization")), []byte("Bearer "+apiToken))
	if r.Method != "POST" || (!api && r.Header.Get("Origin") != "https://"+r.Host) || r.Header.Get("Content-Type") != "application/json" {
		w.WriteHeader(403)
		return
	}
	var p struct{ A, V string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&p) != nil {
		w.WriteHeader(400)
		return
	}
	h.Set("Content-Type", "application/json")
	if r.URL.Path == "/login" {
		authMu.Lock()
		defer authMu.Unlock()
		if time.Now().Before(blocked) {
			w.WriteHeader(429)
			return
		}
		if subtle.ConstantTimeCompare([]byte(pin), []byte(p.V)) != 1 {
			failures++
			if failures >= 5 {
				blocked = time.Now().Add(time.Minute)
				failures = 0
			}
			w.WriteHeader(401)
			return
		}
		failures = 0
		expiry := time.Now().UTC().Add(90 * 24 * time.Hour).Format("20060102150405")
		http.SetCookie(w, &http.Cookie{Name: "__Host-mini", Value: expiry + "." + signed(expiry), Secure: true, HttpOnly: true, Path: "/", SameSite: http.SameSiteStrictMode, MaxAge: 7776000})
	} else if !api && !valid(r) {
		w.WriteHeader(401)
		return
	} else if r.URL.Path == "/logout" {
		http.SetCookie(w, &http.Cookie{Name: "__Host-mini", Path: "/", Secure: true, HttpOnly: true, MaxAge: -1})
	} else if r.URL.Path == "/state" {
		json.NewEncoder(w).Encode(snapshot())
		return
	} else if r.URL.Path == "/action" {
		if e := action(p.A, p.V); e != nil {
			w.WriteHeader(409)
			io.WriteString(w, "{}")
			return
		}
	} else {
		w.WriteHeader(404)
		return
	}
	io.WriteString(w, "{}")
}
func main() {
	profile.Name = "Станция"
	if err := json.Unmarshal([]byte(read(root+"settings.json")), &profile); err != nil {
		log.Fatal("invalid settings.json")
	}
	if len(profile.Models) > 0 && (!strings.HasSuffix(profile.BridgeConfig, ".json") || strings.ContainsAny(profile.BridgeConfig, "/\\") || strings.HasPrefix(profile.BridgeConfig, ".")) {
		log.Fatal("invalid bridge config name")
	}
	apiToken = read(root + "ha-api.key")
	pin = read(root + "pin")
	if len(pin) != 10 {
		log.Fatal("pin unavailable")
	}
	secret = []byte(read(root + "session"))
	if len(secret) != 64 {
		log.Fatal("session unavailable")
	}
	go sample()
	server := http.Server{Addr: "0.0.0.0:9443", Handler: http.HandlerFunc(serve), ReadTimeout: 6 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 30 * time.Second}
	log.Fatal(server.ListenAndServeTLS(root+"cert.pem", root+"key.pem"))
}
