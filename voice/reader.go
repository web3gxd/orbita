// Package voice reads explicitly listed Home Assistant entities. It has no service calls.
package voice

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Reading struct {
	ID     string
	Label  string
	Unit   string
	Values map[string]string
	// When is an optional regexp against the raw state of another entity in this group.
	WhenID, When string
	Format       string
}
type Group struct {
	Match       string
	Label       string
	FreshnessID string
	MaxAge      int
	Readings    []Reading
}
type Reader struct {
	HA     string
	Key    string
	Groups []Group
}

var idPattern = regexp.MustCompile("^(sensor|binary_sensor|fan|switch|media_player|climate|water_heater|light|vacuum|weather)[.][a-z0-9_]+$")
var command = regexp.MustCompile(`(^|[ ,])(включи|выключи|запусти|останови|поставь|прибавь|убавь|открой|закрой|нагрей|измени|установи)([ ,.!?]|$)`)
var httpClient = http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (r Reader) state(ctx context.Context, id string) string {
	if !idPattern.MatchString(id) || r.Key == "" {
		return ""
	}
	u, e := url.Parse(r.HA)
	if e != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	req, e := http.NewRequestWithContext(ctx, "GET", r.HA+"/api/states/"+id, nil)
	if e != nil {
		return ""
	}
	req.Header.Set("Authorization", "Bearer "+r.Key)
	res, e := httpClient.Do(req)
	if e != nil {
		return ""
	}
	defer res.Body.Close()
	var s struct{ State string }
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&s) != nil {
		return ""
	}
	if s.State == "unknown" || s.State == "unavailable" {
		return ""
	}
	return s.State
}
func describe(m Reading, states map[string]string) string {
	if m.WhenID != "" {
		if ok, _ := regexp.MatchString(m.When, states[m.WhenID]); !ok {
			return ""
		}
	}
	raw := states[m.ID]
	if raw == "" {
		return ""
	}
	if m.Values != nil {
		return m.Values[raw]
	}
	var n float64
	if m.Format == "until" {
		end, e := time.Parse(time.RFC3339, raw)
		if e != nil {
			return ""
		}
		n = math.Ceil(time.Until(end).Minutes())
		if n < 0 || n > 1440 {
			return ""
		}
	} else {
		v, e := strconv.ParseFloat(raw, 64)
		if e != nil || math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 100000 {
			return ""
		}
		n = v
		if m.Format == "hours" {
			n = math.Round(v * 60)
		}
	}
	return m.Label + " " + strings.ReplaceAll(strconv.FormatFloat(math.Round(n*10)/10, 'f', -1, 64), ".", ",") + m.Unit
}
func (r Reader) Answer(ctx context.Context, text string) string {
	text = strings.ToLower(text)
	if command.MatchString(text) {
		return "Я могу только проверить состояние техники."
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	for _, group := range r.Groups {
		if ok, _ := regexp.MatchString(group.Match, text); !ok {
			continue
		}
		ids := map[string]bool{}
		for _, m := range group.Readings {
			ids[m.ID] = true
		}
		if group.FreshnessID != "" {
			ids[group.FreshnessID] = true
		}
		if len(ids) > 12 {
			break
		}
		states := map[string]string{}
		var wg sync.WaitGroup
		var mu sync.Mutex
		for id := range ids {
			wg.Add(1)
			go func() { defer wg.Done(); v := r.state(ctx, id); mu.Lock(); states[id] = v; mu.Unlock() }()
		}
		wg.Wait()
		if group.FreshnessID != "" {
			stamp, e := time.Parse(time.RFC3339, states[group.FreshnessID])
			if e != nil || time.Since(stamp) < 0 || time.Since(stamp) > time.Duration(group.MaxAge)*time.Second {
				return group.Label + ". Нет свежих показаний."
			}
		}
		parts := []string{}
		for _, m := range group.Readings {
			if v := describe(m, states); v != "" {
				parts = append(parts, v)
			}
		}
		if len(parts) == 0 {
			return group.Label + ". Данные сейчас недоступны."
		}
		return fmt.Sprintf("%s. %s.", group.Label, strings.Join(parts, ", "))
	}
	return "Нет подходящего датчика для этого вопроса."
}
