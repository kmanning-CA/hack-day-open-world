package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestShutdownClosesClientsAndStopsWorkers(t *testing.T) {
	for i := 0; i < 3; i++ {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- run(ctx, listener, slog.New(slog.NewTextHandler(io.Discard, nil))) }()
		url := "ws://" + listener.Addr().String() + "/ws"
		active, _, err := websocket.DefaultDialer.Dial(url, nil)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		if err := active.WriteJSON(map[string]string{"type": "join"}); err != nil {
			cancel()
			t.Fatal(err)
		}
		active.SetReadDeadline(time.Now().Add(5 * time.Second))
		var welcome struct {
			Type string `json:"type"`
		}
		if err := active.ReadJSON(&welcome); err != nil || welcome.Type != "welcome" {
			cancel()
			t.Fatalf("welcome: %+v, %v", welcome, err)
		}
		idle, _, err := websocket.DefaultDialer.Dial(url, nil)
		if err != nil {
			cancel()
			active.Close()
			t.Fatal(err)
		}
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("shutdown: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("server workers did not stop")
		}
		for _, conn := range []*websocket.Conn{active, idle} {
			conn.SetReadDeadline(time.Now().Add(time.Second))
			for {
				if _, _, err := conn.ReadMessage(); err != nil {
					if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
						t.Fatal("client timed out instead of being closed")
					}
					break
				}
			}
			conn.Close()
		}
	}
}
