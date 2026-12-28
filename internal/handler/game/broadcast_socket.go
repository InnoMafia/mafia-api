package game

import (
	"context"
	"net/http"
	"sync"
	"time"

	"golang.org/x/net/websocket"
)

// Only send a wake-up signal. Each connection rechecks its own token and
// visibility, including when a grant expires without an incoming command.
type feedRegistry struct {
	mu        sync.Mutex
	listeners map[chan struct{}]string
}

func (r *feedRegistry) subscribe(event string) (chan struct{}, func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.listeners == nil {
		r.listeners = map[chan struct{}]string{}
	}
	ch := make(chan struct{}, 1)
	r.listeners[ch] = event
	return ch, func() { r.mu.Lock(); delete(r.listeners, ch); r.mu.Unlock() }
}
func (r *feedRegistry) notify(event string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for ch, id := range r.listeners {
		if event == "" || id == event {
			select {
			case ch <- struct{}{}:
			default:
			}
		}
	}
}

func (s *Service) BroadcastSocket(w http.ResponseWriter, r *http.Request) {
	websocket.Handler(func(ws *websocket.Conn) {
		ws.MaxPayloadBytes = 256
		ws.SetDeadline(time.Now().Add(5 * time.Second))
		// The secret stays in the first message, never in the request URL.
		var token string
		if websocket.Message.Receive(ws, &token) != nil || token == "" {
			return
		}
		ws.SetReadDeadline(time.Time{})
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		go func() { var unused string; websocket.Message.Receive(ws, &unused); cancel() }()
		refresh := time.NewTicker(2 * time.Second)
		defer refresh.Stop()
		var changes chan struct{}
		for {
			frame, err := s.access.Broadcast(ctx, token)
			if err != nil {
				return
			}
			if changes == nil {
				var unsubscribe func()
				changes, unsubscribe = s.feeds.subscribe(frame.Event)
				defer unsubscribe()
			}
			ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if websocket.JSON.Send(ws, frame) != nil {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-changes:
			case <-refresh.C:
			}
		}
	}).ServeHTTP(w, r)
}
