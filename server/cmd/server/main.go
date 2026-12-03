package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"github.com/kmanning-CA/hack-day-open-world/server/internal/character"
	"github.com/kmanning-CA/hack-day-open-world/server/internal/game"
	gameNet "github.com/kmanning-CA/hack-day-open-world/server/internal/net"
	"github.com/kmanning-CA/hack-day-open-world/server/internal/quest"
	"github.com/kmanning-CA/hack-day-open-world/server/internal/world"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	listener, err := net.Listen("tcp", ":8080")
	if err != nil {
		logger.Error("listen failed", "error", err)
		os.Exit(1)
	}
	if err := run(ctx, listener, logger); err != nil {
		logger.Error("server stopped with error", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, listener net.Listener, logger *slog.Logger) error {
	optionsPath := os.Getenv("GAME_CHARACTER_OPTIONS")
	if optionsPath == "" {
		for _, candidate := range []string{
			filepath.Join("data", "character_options.json"),
			filepath.Join("..", "..", "data", "character_options.json"),
		} {
			if _, err := os.Stat(candidate); err == nil {
				optionsPath = candidate
				break
			}
		}
		if optionsPath == "" {
			return errors.New("character options file not found; set GAME_CHARACTER_OPTIONS")
		}
	}
	options, err := character.LoadOptions(optionsPath)
	if err != nil {
		return err
	}
	questPath := os.Getenv("GAME_QUESTS")
	lootPath := os.Getenv("GAME_LOOT_TABLES")
	var questContent *quest.Content
	if questPath == "" && lootPath == "" {
		questContent, err = quest.LoadDefaultContent()
	} else if questPath == "" || lootPath == "" {
		return errors.New("set both GAME_QUESTS and GAME_LOOT_TABLES, or neither")
	} else {
		questContent, err = quest.LoadContentPaths(questPath, lootPath)
	}
	if err != nil {
		return err
	}
	databasePath := os.Getenv("GAME_DB")
	if databasePath == "" {
		databasePath = "world.db"
	}
	characters, err := character.Open(databasePath, options)
	if err != nil {
		return err
	}
	defer characters.Close()

	gameCtx, stopGame := context.WithCancel(context.Background())
	defer stopGame()
	worldGame := game.NewWithQuestContent(questContent)
	gameDone := make(chan struct{})
	go func() { defer close(gameDone); worldGame.Run(gameCtx) }()
	ws := &gameNet.Server{Logger: logger, Game: worldGame, Chunks: world.NewCache(42), Characters: characters}
	mux := http.NewServeMux()
	mux.Handle("/ws", ws)
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	serveDone := make(chan error, 1)
	go func() { serveDone <- server.Serve(listener) }()
	logger.Info("listening", "address", listener.Addr().String(), "websocket", "/ws")
	var serveErr error
	serveReturned := false
	select {
	case <-ctx.Done():
		logger.Info("shutdown requested")
	case serveErr = <-serveDone:
		serveReturned = true
		if errors.Is(serveErr, http.ErrServerClosed) {
			serveErr = nil
		}
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	wsErr := ws.Shutdown(shutdownCtx)
	httpErr := server.Shutdown(shutdownCtx)
	if httpErr != nil {
		_ = server.Close()
	}
	stopGame()
	<-gameDone
	if !serveReturned {
		err := <-serveDone
		if !errors.Is(err, http.ErrServerClosed) {
			serveErr = err
		}
	}
	if err := errors.Join(serveErr, wsErr, httpErr); err != nil {
		return err
	}
	logger.Info("shutdown complete")
	return nil
}
