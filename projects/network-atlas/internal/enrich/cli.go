package enrich

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"udit.ca/network-atlas/internal/agentcli"
	"udit.ca/network-atlas/internal/model"
)

// Asker puts one prompt to the configured agent CLI. *agentcli.Service
// implements it, with a deadline for each prompt.
type Asker interface {
	Ask(ctx context.Context, prompt string) (agentcli.Reply, error)
}

// CLIEnricher implements model.Enricher over the agent CLI.
type CLIEnricher struct{ asker Asker }

var _ model.Enricher = (*CLIEnricher)(nil)

// NewCLIEnricher returns an Enricher that asks through asker.
func NewCLIEnricher(asker Asker) *CLIEnricher { return &CLIEnricher{asker: asker} }

// Enrich implements model.Enricher. It asks a second time when the first answer
// has no valid entry, but not when the CLI failed.
func (e *CLIEnricher) Enrich(ctx context.Context, request model.EnrichRequest) (model.EnrichResult, error) {
	result, err := e.attempt(ctx, request, false)
	if !errors.Is(err, errBadAnswer) {
		return result, err
	}
	second, err := e.attempt(ctx, request, true)
	second.Calls += result.Calls
	return second, err
}

// errBadAnswer marks an answer that is worth asking for again.
var errBadAnswer = errors.New("the agent CLI gave no usable answer")

func (e *CLIEnricher) attempt(ctx context.Context, request model.EnrichRequest, again bool) (model.EnrichResult, error) {
	prompt, err := buildPrompt(request, again)
	if err != nil {
		return model.EnrichResult{}, err
	}
	reply, err := e.asker.Ask(ctx, prompt)
	result := model.EnrichResult{CLI: reply.CLI, Model: reply.Model}
	if reply.Started {
		result.Calls = 1
	}
	if err != nil {
		return result, err
	}
	result.Answers, err = DecodeAnswers(bareObject([]byte(reply.Text)), request)
	if err != nil {
		return result, fmt.Errorf("%w: %w", errBadAnswer, err)
	}
	return result, nil
}

// bareObject takes the JSON object out of a code fence or of text around it.
func bareObject(output []byte) []byte {
	output = bytes.TrimSpace(output)
	first, last := bytes.IndexByte(output, '{'), bytes.LastIndexByte(output, '}')
	if json.Valid(output) || first < 0 || last < first {
		return output
	}
	return output[first : last+1]
}
