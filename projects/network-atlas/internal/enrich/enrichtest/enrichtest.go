// Package enrichtest provides a model.Enricher for tests that sends nothing.
package enrichtest

import (
	"context"
	"slices"
	"sync"

	"udit.ca/network-atlas/internal/model"
)

// What the fake reports when it has no Reply.
const (
	CLI       = "fake"
	Model     = "fake-model"
	Name      = "Fake name"
	Rationale = "Made up for a test."
)

// Enricher answers from memory and keeps the requests it was given. The zero
// value calls every device a computer. It is safe for concurrent use.
type Enricher struct {
	// Reply answers a request when it is set. Set it before the first call.
	Reply func(ctx context.Context, request model.EnrichRequest) (model.EnrichResult, error)

	mu       sync.Mutex
	requests []model.EnrichRequest
}

var _ model.Enricher = (*Enricher)(nil)

// Enrich implements model.Enricher.
func (e *Enricher) Enrich(ctx context.Context, request model.EnrichRequest) (model.EnrichResult, error) {
	e.mu.Lock()
	e.requests = append(e.requests, request)
	e.mu.Unlock()
	if e.Reply != nil {
		return e.Reply(ctx, request)
	}
	return Answer(request), nil
}

// Requests returns the requests so far, oldest first.
func (e *Enricher) Requests() []model.EnrichRequest {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.requests)
}

// Answer is a valid result with an answer about every device of a request.
func Answer(request model.EnrichRequest) model.EnrichResult {
	result := model.EnrichResult{CLI: CLI, Model: Model, Calls: 1, Answers: map[string]model.EnrichAnswer{}}
	for _, device := range request.Devices {
		result.Answers[device.Key] = model.EnrichAnswer{
			Type: model.TypeComputer, Name: Name, Confidence: model.ConfidenceMedium, Rationale: Rationale,
		}
	}
	return result
}
