package voice

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestReadOnly(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.URL.Path != "/api/states/sensor.demo" {
			t.Error("wrong request")
		}
		fmt.Fprint(w, `{"state":"22.54"}`)
	}))
	defer server.Close()
	q := Reader{HA: server.URL, Key: "test", Groups: []Group{{Match: "комнат", Label: "Дома", Readings: []Reading{{ID: "sensor.demo", Label: "температура", Unit: "°C"}, {ID: "sensor../bad"}}}}}
	if !strings.Contains(q.Answer(context.Background(), "Сколько градусов в комнате"), "22,5") {
		t.Fatal("no temperature")
	}
	q.Answer(context.Background(), "включи свет в комнате")
	q.Answer(context.Background(), "новости")
	if calls.Load() != 1 {
		t.Fatal("unexpected access")
	}
}
