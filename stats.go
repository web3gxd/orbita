package main

import (
	"encoding/json"
	"io"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

func num(s string) float64    { v, _ := strconv.ParseFloat(s, 64); return v }
func round(n float64) float64 { return math.Round(10*n) / 10 }

var client = http.Client{Timeout: 1800 * time.Millisecond, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func get(url, key string) M {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	r, e := client.Do(req)
	if e != nil {
		return nil
	}
	defer r.Body.Close()
	var v M
	if r.StatusCode != 200 || json.NewDecoder(io.LimitReader(r.Body, 32768)).Decode(&v) != nil {
		return nil
	}
	return v
}
func health() M { return get("http://127.0.0.1:8443/healthz", "") }
func status() M {
	p, e := run(g+"bin/alisa-standalone", "status")
	var s M
	if e != nil || json.Unmarshal(p, &s) != nil {
		return M{"phase": "stopped"}
	}
	settings, _ := s["settings"].(M)
	return M{"phase": s["phase"], "led": s["led_style"], "voice": settings["voice"], "login": s["login_saved"], "connected": s["agent_connected"], "calls": s["calls"]}
}

var mu sync.Mutex
var history [][3]float64
var air M

func sample() {
	var prev, free float64
	for i := 0; ; i++ {
		f := strings.Fields(strings.Split(read("/proc/stat"), "\n")[0])
		var t, idle float64
		for k := 1; k < len(f) && k <= 8; k++ {
			t += num(f[k])
			if k == 4 || k == 5 {
				idle += num(f[k])
			}
		}
		var total, avail float64
		for _, l := range strings.Split(read("/proc/meminfo"), "\n") {
			a := strings.Fields(l)
			if len(a) < 2 {
				continue
			}
			if a[0] == "MemTotal:" {
				total = num(a[1])
			}
			if a[0] == "MemAvailable:" {
				avail = num(a[1])
			}
		}
		temp := num(read("/sys/class/thermal/thermal_zone0/temp")) / 1000
		if total > 0 && t > prev && prev > 0 {
			mu.Lock()
			history = append(history, [3]float64{round(100 * (1 - (idle-free)/(t-prev))), round(100 * (1 - avail/total)), round(temp)})
			if len(history) > 60 {
				history = history[1:]
			}
			mu.Unlock()
		}
		prev, free = t, idle
		if i%15 == 0 {
			go func() {
				key := read(b + "air.key")
				m := M{}
				if key != "" && profile.HA != "" {
					for _, k := range []string{"temperature", "humidity", "pm25"} {
						if profile.Air[k] == "" {
							continue
						}
						s, _ := get(profile.HA+"/api/states/"+profile.Air[k], key)["state"].(string)
						if n, e := strconv.ParseFloat(s, 64); e == nil && n >= -100 && n <= 5000 {
							m[k] = n
						}
					}
				}
				mu.Lock()
				air = m
				mu.Unlock()
			}()
		}
		time.Sleep(2 * time.Second)
	}
}
func events() []M {
	f, e := os.Open(b + "bridge.log")
	if e != nil {
		return nil
	}
	defer f.Close()
	if st, e := f.Stat(); e == nil && st.Size() > 131072 {
		f.Seek(-131072, 2)
	}
	raw, _ := io.ReadAll(io.LimitReader(f, 131072))
	items := []M{}
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.Contains(line, "router_response") && !strings.Contains(line, "native_route\"") {
			continue
		}
		var row struct {
			Msg, Time, Route, Model string
			Searches                int
			Classifier              bool
		}
		if json.Unmarshal([]byte(line), &row) != nil || row.Classifier {
			continue
		}
		when, e := time.Parse(time.RFC3339Nano, row.Time)
		if e != nil {
			continue
		}
		name := ""
		if row.Msg == "native_route" {
			if row.Route == "home" {
				name = "Home Assistant"
			} else if row.Route == "yandex" {
				name = "Яндекс"
			}
		}
		if row.Msg == "router_response" {
			if strings.HasPrefix(row.Model, "deepseek/") {
				name = "DeepSeek"
			} else if strings.HasPrefix(row.Model, "moonshotai/") {
				name = "Kimi K3"
			}
		}
		if name != "" {
			items = append(items, M{"at": when.Unix(), "name": name, "web": row.Searches})
		}
	}
	if len(items) > 8 {
		items = items[len(items)-8:]
	}
	return items
}
func snapshot() M {
	s := status()
	s["boot"] = read(cli+"native-autostart") != ""
	s["bridge"] = health()["status"] == "ok"
	var cfg struct {
		Model string `json:"llm_model"`
		Tools struct {
			Web bool `json:"web"`
		} `json:"assistant_tools"`
	}
	json.Unmarshal([]byte(read(b+profile.BridgeConfig)), &cfg)
	s["name"] = profile.Name
	s["models"] = profile.Models
	s["supportsWeb"] = profile.WebModels[cfg.Model] != ""
	s["searchLabel"] = profile.WebModels[cfg.Model]
	s["fallback"] = profile.Backup[cfg.Model]
	s["model"] = cfg.Model
	s["web"] = cfg.Tools.Web
	var disk syscall.Statfs_t
	if syscall.Statfs("/data", &disk) == nil {
		s["free"] = round(float64(disk.Bavail) * float64(disk.Bsize) / 1048576)
		s["disk"] = round(float64(disk.Blocks) * float64(disk.Bsize) / 1048576)
	}
	for _, l := range strings.Split(read("/proc/net/wireless"), "\n") {
		f := strings.Fields(l)
		if len(f) > 3 && f[0] == "wlan0:" {
			s["signal"] = num(f[3])
		}
	}
	if f := strings.Fields(read("/proc/uptime")); len(f) > 0 {
		s["uptime"] = int(num(f[0]))
	}
	launch := read("/system/vendor/quasar/launch.json")
	s["otaBlocked"] = launch != "" && !strings.Contains(launch, "--updatesd")
	s["firmware"] = read("/system/vendor/quasar/version_full")
	s["events"] = events()
	mu.Lock()
	s["history"] = history
	s["air"] = air
	mu.Unlock()
	return s
}
