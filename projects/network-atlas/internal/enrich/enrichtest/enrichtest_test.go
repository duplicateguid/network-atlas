package enrichtest

import (
	"context"
	"errors"
	"testing"

	"udit.ca/network-atlas/internal/model"
)

func TestEnricherAnswersEveryDevice(t *testing.T) {
	fake := &Enricher{}
	request := model.EnrichRequest{Devices: []model.EnrichDevice{{Key: "a1"}, {Key: "b2"}}}
	result, err := fake.Enrich(t.Context(), request)
	if err != nil || len(result.Answers) != 2 || result.Answers["b2"].Name != Name || result.Calls != 1 {
		t.Fatalf("Enrich = %+v, %v", result, err)
	}
	if got := fake.Requests(); len(got) != 1 || len(got[0].Devices) != 2 {
		t.Fatalf("Requests = %+v", got)
	}
}

func TestEnricherUsesReply(t *testing.T) {
	want := errors.New("signed out")
	fake := &Enricher{Reply: func(context.Context, model.EnrichRequest) (model.EnrichResult, error) {
		return model.EnrichResult{}, want
	}}
	if _, err := fake.Enrich(t.Context(), model.EnrichRequest{}); !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
}
