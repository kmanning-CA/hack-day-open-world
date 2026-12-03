package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"

	"github.com/kmanning-CA/hack-day-open-world/server/internal/game"
	gameNet "github.com/kmanning-CA/hack-day-open-world/server/internal/net"
	"github.com/kmanning-CA/hack-day-open-world/server/internal/world"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	worldGame := game.New()
	go worldGame.Run(context.Background())
	mux := http.NewServeMux()
	mux.Handle("/ws", &gameNet.Server{Logger: logger, Game: worldGame, Chunks: world.NewCache(42)})
	logger.Info("listening", "address", ":8080", "websocket", "/ws")
	if err := http.ListenAndServe(":8080", mux); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
