// Package quest loads data-defined quest graphs and loot tables.
package quest

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

//go:embed data/*.json
var defaultFiles embed.FS

type Requirement struct {
	Career  string `json:"career,omitempty"`
	AgeBand string `json:"age_band,omitempty"`
	Item    string `json:"item,omitempty"`
}

type Choice struct {
	Text     string      `json:"text"`
	Next     string      `json:"next"`
	Requires Requirement `json:"requires,omitempty"`
}

type Node struct {
	Prompt       string   `json:"prompt,omitempty"`
	Choices      []Choice `json:"choices,omitempty"`
	Outcome      string   `json:"outcome,omitempty"`
	Text         string   `json:"text,omitempty"`
	LootCategory string   `json:"loot_category,omitempty"`
}

type Definition struct {
	ID        string          `json:"id"`
	StartNode string          `json:"start_node"`
	Nodes     map[string]Node `json:"nodes"`
}

type LootEntry struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Weight    int    `json:"weight"`
	MinAmount int    `json:"min_amount"`
	MaxAmount int    `json:"max_amount"`
}

type LootTable struct {
	Category string      `json:"category"`
	Items    []LootEntry `json:"items"`
}

type questFile struct {
	DefaultQuest string       `json:"default_quest"`
	Quests       []Definition `json:"quests"`
}

type lootFile struct {
	LootTables []LootTable `json:"loot_tables"`
}

type Content struct {
	DefaultQuest string
	Quests       map[string]Definition
	LootTables   map[string]LootTable
}

func LoadContentPaths(questsPath, lootPath string) (*Content, error) {
	questReader, err := os.Open(questsPath)
	if err != nil {
		return nil, fmt.Errorf("open quests: %w", err)
	}
	defer questReader.Close()
	lootReader, err := os.Open(lootPath)
	if err != nil {
		return nil, fmt.Errorf("open loot tables: %w", err)
	}
	defer lootReader.Close()
	return LoadContent(questReader, lootReader)
}

func LoadDefaultContent() (*Content, error) {
	questReader, err := defaultFiles.Open("data/quests.json")
	if err != nil {
		return nil, err
	}
	defer questReader.Close()
	lootReader, err := defaultFiles.Open("data/loot_tables.json")
	if err != nil {
		return nil, err
	}
	defer lootReader.Close()
	return LoadContent(questReader, lootReader)
}

func LoadContent(questsReader, lootReader io.Reader) (*Content, error) {
	var questData questFile
	if err := decodeSingleJSON(questsReader, &questData); err != nil {
		return nil, fmt.Errorf("decode quests: %w", err)
	}
	var lootData lootFile
	if err := decodeSingleJSON(lootReader, &lootData); err != nil {
		return nil, fmt.Errorf("decode loot tables: %w", err)
	}
	content := &Content{
		DefaultQuest: questData.DefaultQuest,
		Quests:       make(map[string]Definition, len(questData.Quests)),
		LootTables:   make(map[string]LootTable, len(lootData.LootTables)),
	}
	for _, table := range lootData.LootTables {
		if err := validateLootTable(table); err != nil {
			return nil, err
		}
		if _, exists := content.LootTables[table.Category]; exists {
			return nil, fmt.Errorf("duplicate loot category %q", table.Category)
		}
		content.LootTables[table.Category] = table
	}
	for _, definition := range questData.Quests {
		if _, exists := content.Quests[definition.ID]; exists {
			return nil, fmt.Errorf("duplicate quest ID %q", definition.ID)
		}
		if err := validateDefinition(definition, content.LootTables); err != nil {
			return nil, fmt.Errorf("quest %q: %w", definition.ID, err)
		}
		content.Quests[definition.ID] = definition
	}
	if len(content.Quests) == 0 {
		return nil, errors.New("at least one quest is required")
	}
	if content.DefaultQuest == "" {
		ids := make([]string, 0, len(content.Quests))
		for id := range content.Quests {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		content.DefaultQuest = ids[0]
	}
	if _, exists := content.Quests[content.DefaultQuest]; !exists {
		return nil, fmt.Errorf("default quest %q does not exist", content.DefaultQuest)
	}
	return content, nil
}

func decodeSingleJSON(reader io.Reader, target any) error {
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("file must contain one JSON value")
		}
		return err
	}
	return nil
}

func validateLootTable(table LootTable) error {
	if strings.TrimSpace(table.Category) == "" || len(table.Items) == 0 {
		return errors.New("loot table requires a category and at least one item")
	}
	seen := make(map[string]struct{}, len(table.Items))
	for _, item := range table.Items {
		if strings.TrimSpace(item.ID) == "" || item.ID != strings.TrimSpace(item.ID) || strings.TrimSpace(item.Name) == "" || item.Name != strings.TrimSpace(item.Name) || item.Weight <= 0 || item.Weight > 1_000_000 || item.MinAmount <= 0 || item.MaxAmount < item.MinAmount || item.MaxAmount > 1_000_000 {
			return fmt.Errorf("loot table %q has an invalid item", table.Category)
		}
		if _, exists := seen[item.ID]; exists {
			return fmt.Errorf("loot table %q has duplicate item ID %q", table.Category, item.ID)
		}
		seen[item.ID] = struct{}{}
	}
	return nil
}

func validateDefinition(definition Definition, lootTables map[string]LootTable) error {
	if strings.TrimSpace(definition.ID) == "" || len(definition.Nodes) == 0 {
		return errors.New("quest requires an ID and nodes")
	}
	if _, exists := definition.Nodes[definition.StartNode]; !exists {
		return fmt.Errorf("start node %q does not exist", definition.StartNode)
	}
	if definition.Nodes[definition.StartNode].LootCategory != "" {
		return errors.New("start node must be a decision node")
	}
	for nodeID, current := range definition.Nodes {
		if strings.TrimSpace(nodeID) == "" {
			return errors.New("node IDs cannot be empty")
		}
		terminal := current.LootCategory != ""
		if terminal {
			if current.Outcome == "" || current.Text == "" || len(current.Choices) != 0 {
				return fmt.Errorf("terminal node %q requires outcome and text and cannot have choices", nodeID)
			}
			if _, exists := lootTables[current.LootCategory]; !exists {
				return fmt.Errorf("terminal node %q references unknown loot category %q", nodeID, current.LootCategory)
			}
			continue
		}
		if strings.TrimSpace(current.Prompt) == "" || len(current.Choices) == 0 {
			return fmt.Errorf("decision node %q requires a prompt and choices", nodeID)
		}
		hasFallback := false
		for index, choice := range current.Choices {
			if strings.TrimSpace(choice.Text) == "" {
				return fmt.Errorf("node %q choice %d has empty text", nodeID, index)
			}
			if _, exists := definition.Nodes[choice.Next]; !exists {
				return fmt.Errorf("node %q choice %d targets unknown node %q", nodeID, index, choice.Next)
			}
			if choice.Requires == (Requirement{}) {
				hasFallback = true
			}
		}
		if !hasFallback {
			return fmt.Errorf("decision node %q needs an unrestricted fallback choice", nodeID)
		}
	}
	visiting, visited := map[string]bool{}, map[string]bool{}
	var visit func(string) error
	visit = func(id string) error {
		if visiting[id] {
			return fmt.Errorf("quest graph contains a cycle at node %q", id)
		}
		if visited[id] {
			return nil
		}
		visiting[id] = true
		current := definition.Nodes[id]
		if current.LootCategory == "" {
			for _, choice := range current.Choices {
				if err := visit(choice.Next); err != nil {
					return err
				}
			}
		}
		delete(visiting, id)
		visited[id] = true
		return nil
	}
	if err := visit(definition.StartNode); err != nil {
		return err
	}
	if len(visited) != len(definition.Nodes) {
		return errors.New("all quest nodes must be reachable from the start node")
	}
	return nil
}
