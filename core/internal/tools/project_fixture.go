package tools

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

const (
	FixtureLookupFunction  = "find_project"
	FixturePendingFunction = "read_pending_item"
	FixtureLookupName      = ReadOnlyFixtureNamespace + "." + FixtureLookupFunction
	FixturePendingName     = ReadOnlyFixtureNamespace + "." + FixturePendingFunction
	FixtureLookupID        = "jay-native-fixture-find-project"
	FixturePendingID       = "jay-native-fixture-read-pending-item"
)

type FixtureProject struct {
	ID string `json:"project_id"`
}

type FixturePendingItem struct {
	ProjectID string `json:"project_id"`
	Text      string `json:"pending_item"`
}

type projectFixture struct{ id, item string }

type findFixtureProject struct{ projectFixture }
type readFixturePendingItem struct{ projectFixture }

func NewProjectFixtureTools() ([]Tool, error) {
	var data [32]byte
	if _, err := rand.Read(data[:]); err != nil {
		return nil, errors.New("could not generate project fixture data")
	}
	project := projectFixture{id: hex.EncodeToString(data[:16]), item: "pending-" + hex.EncodeToString(data[16:])}
	return []Tool{findFixtureProject{project}, readFixturePendingItem{project}}, nil
}

func (findFixtureProject) Describe() Definition {
	return Definition{
		Name: FixtureLookupName, Description: "Look up a synthetic project by its name. Returns its opaque project ID.",
		Parameters: []Parameter{{Name: "name", Type: "string", Required: true}}, Permissions: []string{readOnlyFixtureGrant},
	}
}

func (readFixturePendingItem) Describe() Definition {
	return Definition{
		Name: FixturePendingName, Description: "Read one synthetic project's pending item. Pass the project ID returned by find_project.",
		Parameters: []Parameter{{Name: "project_id", Type: "string", Required: true}}, Permissions: []string{readOnlyFixtureGrant},
	}
}

func (t findFixtureProject) Execute(ctx context.Context, req Request) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	name, valid := FixtureArgument(FixtureLookupName, req.Args)
	if !valid || name != "aurora" {
		return Result{}, errors.New("synthetic project was not found")
	}
	return Result{Success: true, Output: FixtureProject{ID: t.id}}, nil
}

func (t readFixturePendingItem) Execute(ctx context.Context, req Request) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	id, valid := FixtureArgument(FixturePendingName, req.Args)
	if !valid || id != t.id {
		return Result{}, errors.New("synthetic project ID was not found")
	}
	return Result{Success: true, Output: FixturePendingItem{ProjectID: t.id, Text: t.item}}, nil
}

func FixtureIdentity(name string) (id, function, parameter string) {
	switch name {
	case ReadOnlyFixtureName:
		return ReadOnlyFixtureID, ReadOnlyFixtureFunction, ""
	case FixtureLookupName:
		return FixtureLookupID, FixtureLookupFunction, "name"
	case FixturePendingName:
		return FixturePendingID, FixturePendingFunction, "project_id"
	default:
		return "", "", ""
	}
}

func FixtureArgument(name string, args map[string]any) (string, bool) {
	id, _, parameter := FixtureIdentity(name)
	if id == "" || args == nil {
		return "", false
	}
	if parameter == "" {
		return "", len(args) == 0
	}
	value, ok := args[parameter].(string)
	if !ok || len(args) != 1 || len(value) > 64 {
		return "", false
	}
	if name == FixturePendingName {
		return value, ValidFixtureMarker(value)
	}
	value = strings.ToLower(strings.TrimSpace(value))
	return value, value != "" && len(value) <= 32 && strings.IndexFunc(value, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-')
	}) == -1
}

func FixtureOutput(name, argument string, result any) (string, bool) {
	switch name {
	case ReadOnlyFixtureName:
		value, ok := result.(string)
		return value, ok && ValidFixtureMarker(value)
	case FixtureLookupName:
		value, ok := result.(FixtureProject)
		if !ok || !ValidFixtureMarker(value.ID) {
			return "", false
		}
		payload, err := json.Marshal(value)
		return string(payload), err == nil
	case FixturePendingName:
		value, ok := result.(FixturePendingItem)
		if !ok || !ValidFixtureMarker(value.ProjectID) || value.ProjectID != argument ||
			!strings.HasPrefix(value.Text, "pending-") || !ValidFixtureMarker(strings.TrimPrefix(value.Text, "pending-")) {
			return "", false
		}
		payload, err := json.Marshal(value)
		return string(payload), err == nil
	default:
		return "", false
	}
}
