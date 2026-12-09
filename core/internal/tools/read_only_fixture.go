package tools

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
)

const (
	ReadOnlyFixtureID        = "jay-native-read-only-fixture"
	ReadOnlyFixtureNamespace = "jay_fixture"
	ReadOnlyFixtureFunction  = "read_marker"
	ReadOnlyFixtureName      = ReadOnlyFixtureNamespace + "." + ReadOnlyFixtureFunction
	readOnlyFixtureGrant     = "jay.native.fixture.read"
)

type ReadOnlyFixture struct{ marker string }

func NewReadOnlyFixture() (*ReadOnlyFixture, error) {
	var marker [16]byte
	if _, err := rand.Read(marker[:]); err != nil {
		return nil, errors.New("could not generate the native fixture marker")
	}
	return &ReadOnlyFixture{marker: hex.EncodeToString(marker[:])}, nil
}

func (*ReadOnlyFixture) Describe() Definition {
	return Definition{
		Name: ReadOnlyFixtureName, Description: "Read the synthetic acceptance-test marker. Pass an empty object.",
		Permissions: []string{readOnlyFixtureGrant},
	}
}

func IsReadOnlyFixture(definition Definition) bool {
	id, _, parameter := FixtureIdentity(definition.Name)
	if id == "" || len(definition.Permissions) != 1 || definition.Permissions[0] != readOnlyFixtureGrant {
		return false
	}
	if parameter == "" {
		return len(definition.Parameters) == 0
	}
	return len(definition.Parameters) == 1 && definition.Parameters[0].Name == parameter &&
		definition.Parameters[0].Required && definition.Parameters[0].Type == "string"
}

func ValidFixtureMarker(marker string) bool {
	raw, err := hex.DecodeString(marker)
	return err == nil && len(raw) == 16 && hex.EncodeToString(raw) == marker
}

func (t *ReadOnlyFixture) Execute(ctx context.Context, request Request) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if request.Args == nil || len(request.Args) != 0 || !ValidFixtureMarker(t.marker) {
		return Result{}, errors.New("invalid native fixture request")
	}
	return Result{Success: true, Output: t.marker}, nil
}
