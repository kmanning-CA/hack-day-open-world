// Package character defines and persists player-created characters.
package character

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("character not found")

type Character struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Gender  string `json:"gender"`
	AgeBand string `json:"age_band"`
	Career  string `json:"career"`
}

type Options struct {
	Genders  []string `json:"genders"`
	AgeBands []string `json:"age_bands"`
	Careers  []string `json:"careers"`
}

var genders = []string{"female", "male", "nonbinary"}
var ageBands = []string{"10-18", "18-30", "50-70"}
var careers = []string{"blacksmith", "carpenter"}

func AvailableOptions() Options {
	return Options{
		Genders:  append([]string(nil), genders...),
		AgeBands: append([]string(nil), ageBands...),
		Careers:  append([]string(nil), careers...),
	}
}

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open character database: %w", err)
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("connect to character database: %w", err)
	}
	const schema = `CREATE TABLE IF NOT EXISTS characters (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		gender TEXT NOT NULL,
		age_band TEXT NOT NULL,
		career TEXT NOT NULL,
		created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("create character schema: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Create(ctx context.Context, value Character) error {
	value.Name = strings.TrimSpace(value.Name)
	if err := Validate(value); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO characters (id, name, gender, age_band, career) VALUES (?, ?, ?, ?, ?)`,
		value.ID, value.Name, value.Gender, value.AgeBand, value.Career,
	)
	if err != nil {
		return fmt.Errorf("save character: %w", err)
	}
	return nil
}

func (s *Store) Get(ctx context.Context, id string) (Character, error) {
	var value Character
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, gender, age_band, career FROM characters WHERE id = ?`, id,
	).Scan(&value.ID, &value.Name, &value.Gender, &value.AgeBand, &value.Career)
	if errors.Is(err, sql.ErrNoRows) {
		return Character{}, ErrNotFound
	}
	if err != nil {
		return Character{}, fmt.Errorf("load character: %w", err)
	}
	return value, nil
}

func Validate(value Character) error {
	if value.ID == "" {
		return errors.New("character ID is required")
	}
	name := strings.TrimSpace(value.Name)
	if name == "" || utf8.RuneCountInString(name) > 32 {
		return errors.New("name must contain 1 to 32 characters")
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return errors.New("name cannot contain control characters")
		}
	}
	if !oneOf(value.Gender, genders) {
		return errors.New("gender must be female, male, or nonbinary")
	}
	if !oneOf(value.AgeBand, ageBands) {
		return errors.New("age band must be 10-18, 18-30, or 50-70")
	}
	if !oneOf(value.Career, careers) {
		return errors.New("career must be blacksmith or carpenter")
	}
	return nil
}

func oneOf(value string, choices []string) bool {
	for _, choice := range choices {
		if value == choice {
			return true
		}
	}
	return false
}
