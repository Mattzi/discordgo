package discordgo

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// fakeGateway answers Identify/Resume with the given payload instead of READY.
func fakeGateway(t *testing.T, reply string) *httptest.Server {
	t.Helper()
	up := websocket.Upgrader{}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/gateway") {
			fmt.Fprintf(w, `{"url":"ws%s/ws"}`, strings.TrimPrefix(srv.URL, "http"))
			return
		}
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		c.WriteMessage(websocket.TextMessage, []byte(`{"op":10,"d":{"heartbeat_interval":41250}}`))
		c.ReadMessage()
		c.WriteMessage(websocket.TextMessage, []byte(reply))
		c.ReadMessage() // wait until the client closes
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestOpenDoesNotDeadlockOnReconnectOpsDuringHandshake(t *testing.T) {
	for name, reply := range map[string]string{
		"invalid session": `{"op":9,"d":false}`,
		"reconnect":       `{"op":7,"d":null}`,
	} {
		t.Run(name, func(t *testing.T) {
			srv := fakeGateway(t, reply)
			old := EndpointGateway
			EndpointGateway = srv.URL + "/gateway"
			t.Cleanup(func() { EndpointGateway = old })

			s, _ := New("Bot x")
			s.sessionID = "old-session"
			done := make(chan error, 1)
			go func() { done <- s.Open() }()

			select {
			case err := <-done:
				if !errors.Is(err, ErrGatewayHandshakeInterrupted) {
					t.Fatalf("Open() error = %v, want ErrGatewayHandshakeInterrupted", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("Open() deadlocked")
			}
			if s.wsConn != nil {
				t.Fatal("websocket not cleaned up after aborted handshake")
			}
			if name == "invalid session" && s.sessionID != "" {
				t.Fatal("non-resumable session info was not discarded")
			}
		})
	}
}
