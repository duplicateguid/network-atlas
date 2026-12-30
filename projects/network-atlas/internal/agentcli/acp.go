package agentcli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"udit.ca/network-atlas/internal/model"
)

// The two requests of the Agent Client Protocol that lead to the list of models.
// The answer to the second one, which opens a session, holds the models that the
// signed-in account may use. No prompt is sent.
const (
	initializeID = 1
	newSessionID = 2

	acpVersion = 1
)

var errNoModels = errors.New("copilot listed no models")

type acpRequest struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      int            `json:"id"`
	Method  string         `json:"method"`
	Params  map[string]any `json:"params"`
}

// acpMessage is the part of a message from copilot that matters here.
type acpMessage struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"` // set for what copilot asks or tells
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
	Result struct {
		Models struct {
			Available []struct {
				ID   string `json:"modelId"`
				Name string `json:"name"`
			} `json:"availableModels"`
		} `json:"models"`
	} `json:"result"`
}

// acpRequests are the two requests, one on each line. The client offers copilot
// no access to files or a terminal.
func acpRequests(dir string) (string, error) {
	const version = "2.0"
	var result strings.Builder
	encoder := json.NewEncoder(&result)
	for _, request := range []acpRequest{
		{version, initializeID, "initialize", map[string]any{
			"protocolVersion": acpVersion,
			"clientCapabilities": map[string]any{
				"fs": map[string]bool{"readTextFile": false, "writeTextFile": false}, "terminal": false,
			},
		}},
		{version, newSessionID, "session/new", map[string]any{"cwd": dir, "mcpServers": []string{}}},
	} {
		if err := encoder.Encode(request); err != nil {
			return "", err
		}
	}
	return result.String(), nil
}

// copilotModels reads the models that copilot offers.
func (i invocation) copilotModels(ctx context.Context) ([]model.AIModel, error) {
	requests, err := acpRequests(i.dir)
	if err != nil {
		return nil, err
	}
	var answer acpMessage
	err = i.converse(ctx, i.acpArguments(), requests, func(line []byte) bool {
		var message acpMessage
		if json.Unmarshal(line, &message) != nil || !message.answers(newSessionID) {
			return false
		}
		answer = message
		return true
	})
	if err != nil {
		return nil, err
	}
	if answer.Error != nil {
		return nil, fmt.Errorf("%w: %s", errNoModels, reason(answer.Error.Message))
	}
	models := answer.models()
	if len(models) == 0 {
		return nil, errNoModels
	}
	return models, nil
}

// answers reports whether a message is the answer to a request.
func (m acpMessage) answers(id int) bool {
	return m.Method == "" && string(m.ID) == fmt.Sprint(id)
}

// models lists the distinct models with a usable ID.
func (m acpMessage) models() []model.AIModel {
	var result []model.AIModel
	seen := map[string]bool{}
	for _, offered := range m.Result.Models.Available {
		if !ValidModel(offered.ID) || seen[offered.ID] {
			continue
		}
		seen[offered.ID] = true
		name := reason(offered.Name)
		if name == "" {
			name = offered.ID
		}
		result = append(result, model.AIModel{ID: offered.ID, Name: name})
	}
	return result
}
