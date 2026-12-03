package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"

	"github.com/kmanning-CA/hack-day-open-world/server/internal/game"
	gameNet "github.com/kmanning-CA/hack-day-open-world/server/internal/net"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	worldGame := game.New()
	go worldGame.Run(context.Background())
	mux := http.NewServeMux()
	mux.Handle("/ws", &gameNet.Server{Seed: 42, Logger: logger, Game: worldGame})
	logger.Info("listening", "address", ":8080", "websocket", "/ws")
	if err := http.ListenAndServe(":8080", mux); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
