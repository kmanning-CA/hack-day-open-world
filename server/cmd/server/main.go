package main

import (
	"log/slog"
	"net/http"
	"os"

	gameNet "github.com/kmanning-CA/hack-day-open-world/server/internal/net"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	mux := http.NewServeMux()
	mux.Handle("/ws", &gameNet.Server{Seed: 42, Logger: logger})
	logger.Info("listening", "address", ":8080", "websocket", "/ws")
	if err := http.ListenAndServe(":8080", mux); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
