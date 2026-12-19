package ws

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestIdleHeartbeatAndBroadcast(t *testing.T) {
	hub := NewHub()
	hub.heartbeat = 15 * time.Millisecond
	server := httptest.NewServer(http.HandlerFunc(hub.HandleWS))
	defer server.Close()
	client, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if err := client.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	ping := client.PingHandler()
	pings := 0
	client.SetPingHandler(func(data string) error { pings++; return ping(data) })
	read := func() string {
		t.Helper()
		var m struct {
			Type string `json:"type"`
		}
		if err := client.ReadJSON(&m); err != nil {
			t.Fatal(err)
		}
		return m.Type
	}
	if read() != "heartbeat" || pings == 0 || hub.ClientCount() != 1 {
		t.Fatal("missing idle signal or ping")
	}
	hub.Broadcast(map[string]string{"type": "tasks_changed"})
	for {
		event := read()
		if event == "heartbeat" {
			continue
		}
		if event != "tasks_changed" {
			t.Fatal(event)
		}
		break
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for hub.ClientCount() != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if hub.ClientCount() != 0 {
		t.Fatal("disconnected client still registered")
	}
}
