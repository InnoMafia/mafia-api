package mafiaapi

import _ "embed"

//go:embed gen/openapi/mafia/platform/v1/platform.openapi.json
var openAPI string

//go:embed gen/openapi/mafia/game/v1/game.openapi.json
var gamesOpenAPI string

// OpenAPI returns the generated HTTP contract.
func OpenAPI() string {
	return openAPI
}

func GamesOpenAPI() string { return gamesOpenAPI }
