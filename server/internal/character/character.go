// Package character defines and persists player-created characters.
package character

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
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

func LoadOptions(path string) (Options, error) {
	file, err := os.Open(path)
	if err != nil {
		return Options{}, fmt.Errorf("open character options: %w", err)
	}
	defer file.Close()
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	var options Options
	if err := decoder.Decode(&options); err != nil {
		return Options{}, fmt.Errorf("decode character options: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return Options{}, errors.New("character options must contain one JSON object")
		}
		return Options{}, fmt.Errorf("decode character options: %w", err)
	}
	if err := options.Validate(); err != nil {
		return Options{}, fmt.Errorf("invalid character options: %w", err)
	}
	return cloneOptions(options), nil
}

type Store struct {
	db      *sql.DB
	options Options
}

func Open(path string, options Options) (*Store, error) {
	if err := options.Validate(); err != nil {
		return nil, fmt.Errorf("invalid character options: %w", err)
	}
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
	return &Store{db: db, options: cloneOptions(options)}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Options() Options { return cloneOptions(s.options) }

func (s *Store) Create(ctx context.Context, value Character) error {
	value.Name = strings.TrimSpace(value.Name)
	if err := s.options.ValidateCharacter(value); err != nil {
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

func (o Options) ValidateCharacter(value Character) error {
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
	if !oneOf(value.Gender, o.Genders) {
		return fmt.Errorf("gender must be one of: %s", strings.Join(o.Genders, ", "))
	}
	if !oneOf(value.AgeBand, o.AgeBands) {
		return fmt.Errorf("age band must be one of: %s", strings.Join(o.AgeBands, ", "))
	}
	if !oneOf(value.Career, o.Careers) {
		return fmt.Errorf("career must be one of: %s", strings.Join(o.Careers, ", "))
	}
	return nil
}

func (o Options) Validate() error {
	if err := validateChoices("genders", o.Genders); err != nil {
		return err
	}
	if err := validateChoices("age bands", o.AgeBands); err != nil {
		return err
	}
	return validateChoices("careers", o.Careers)
}

func validateChoices(name string, choices []string) error {
	if len(choices) == 0 {
		return fmt.Errorf("%s cannot be empty", name)
	}
	seen := make(map[string]struct{}, len(choices))
	for _, choice := range choices {
		if strings.TrimSpace(choice) == "" || choice != strings.TrimSpace(choice) {
			return fmt.Errorf("%s must contain non-empty trimmed values", name)
		}
		if _, exists := seen[choice]; exists {
			return fmt.Errorf("%s contains duplicate value %q", name, choice)
		}
		seen[choice] = struct{}{}
	}
	return nil
}

func cloneOptions(options Options) Options {
	return Options{
		Genders:  append([]string(nil), options.Genders...),
		AgeBands: append([]string(nil), options.AgeBands...),
		Careers:  append([]string(nil), options.Careers...),
	}
}

func oneOf(value string, choices []string) bool {
	for _, choice := range choices {
		if value == choice {
			return true
		}
	}
	return false
}
