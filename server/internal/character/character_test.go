package character

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadOptionsAndValidateCharacter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "options.json")
	data := `{"genders":["female","male"],"age_bands":["18-30"],"careers":["smith"]}`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	options, err := LoadOptions(path)
	if err != nil {
		t.Fatal(err)
	}
	valid := Character{ID: "player-1", Name: "Ada", Gender: "female", AgeBand: "18-30", Career: "smith"}
	if err := options.ValidateCharacter(valid); err != nil {
		t.Fatalf("valid character rejected: %v", err)
	}
	valid.Career = "unknown"
	if err := options.ValidateCharacter(valid); err == nil {
		t.Fatal("unknown career accepted")
	}
}

func TestStoreCreateAndLoad(t *testing.T) {
	options := Options{
		Genders:  []string{"female", "male", "nonbinary"},
		AgeBands: []string{"10-18", "18-30", "50-70"},
		Careers:  []string{"blacksmith", "carpenter"},
	}
	store, err := Open(filepath.Join(t.TempDir(), "characters.db"), options)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	want := Character{ID: "stable-id", Name: " Ada ", Gender: "female", AgeBand: "18-30", Career: "blacksmith"}
	if err := store.Create(context.Background(), want); err != nil {
		t.Fatal(err)
	}
	want.Name = "Ada"
	got, err := store.Get(context.Background(), want.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("loaded character = %+v, want %+v", got, want)
	}
	if err := store.Create(context.Background(), want); err == nil {
		t.Fatal("duplicate character ID accepted")
	}
}
