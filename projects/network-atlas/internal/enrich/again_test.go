package enrich

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"udit.ca/network-atlas/internal/model"
)

// askAgain asks again about a device, waits for the answer and returns the
// rejected names that were sent.
func (h *harness) askAgain(t *testing.T, id string) []string {
	t.Helper()
	if err := h.RunDevice(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	synctest.Wait()
	requests := h.enricher.Requests()
	return requests[len(requests)-1].Devices[0].RejectedNames
}

func expectNames(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s = %q, want %q", what, got, want)
	}
}

func TestAskingAgainRejectsEarlierNames(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, newDevice("d1"))
		h.answerWith("Hall TV")
		h.runNow(t)
		expectNames(t, "the first request", h.enricher.Requests()[0].Devices[0].RejectedNames)

		h.answerWith("Den TV")
		expectNames(t, "rejected", h.askAgain(t, "d1"), "Hall TV")
		expectNames(t, "suggested", h.suggested("d1", model.FieldName), "Den TV")

		h.answerWith(" hall tv ") // a repeat is dropped and changes nothing
		expectNames(t, "rejected", h.askAgain(t, "d1"), "Hall TV", "Den TV")
		expectNames(t, "suggested", h.suggested("d1", model.FieldName), "Den TV")
		expectNames(t, "stored", h.store.state("d1").ProposedNames, "Hall TV", "Den TV")

		h.store.change("d1", func(device *model.Device) { device.EvidenceHash = "changed" })
		preview := h.status(t).Preview
		h.runNow(t)
		requests := h.enricher.Requests()
		expectNames(t, "the preview", preview.Devices[0].RejectedNames)
		expectNames(t, "an ordinary run", requests[len(requests)-1].Devices[0].RejectedNames)
	})
}

// Suggestions from before the names were kept are remembered when the user asks
// again, also when the request then fails.
func TestAskingAgainRemembersAWaitingName(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		device := newDevice("d1")
		device.Facts = append(device.Facts, fact(model.FieldName, "Waiting", model.SourceAI, model.LevelSuggested))
		h := newHarness(t, device)
		h.enricher.Reply = func(context.Context, model.EnrichRequest) (model.EnrichResult, error) {
			return model.EnrichResult{Calls: 1}, errTest
		}
		expectNames(t, "rejected", h.askAgain(t, "d1"), "Waiting")
		expectNames(t, "stored", h.store.state("d1").ProposedNames, "Waiting")
	})
}

func TestRejectedNamesFollowTheLimits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		device := newDevice("d1")
		device.Facts = append(device.Facts, fact(model.FieldName, "Typed by me", model.SourceUser, model.LevelYours))
		h := newHarness(t, device)
		h.store.states["d1"] = model.Enrichment{DeviceID: "d1", ProposedNames: []string{
			"Hall TV", "lamp-00:00:5e:00:53:01", testUser + " laptop", testUser, strings.ToUpper(testUser) + " Laptop",
		}}
		h.answerWith("* laptop") // the name as it was sent
		expectNames(t, "rejected", h.askAgain(t, "d1"), "Hall TV", "lamp-*", "* laptop")
		expectNames(t, "suggested", h.suggested("d1", model.FieldName))

		h.settings.set(func(s *fakeSettings) { s.value.Send.Names = false })
		h.answerWith("Hall TV") // still a repeat, although the model was not told
		expectNames(t, "rejected without names", h.askAgain(t, "d1"))
		expectNames(t, "suggested", h.suggested("d1", model.FieldName))
	})
}

func TestAskingAgainOffersANameBesideASetOne(t *testing.T) {
	for name, test := range map[string]struct {
		level        model.Level
		answer, want string
	}{
		"beside yours":      {model.LevelYours, "Den TV", "Den TV"},
		"beside the stated": {model.LevelStated, "Den TV", "Den TV"},
		"the one shown":     {model.LevelYours, "hall tv", ""},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// Both fields are set, so the device never waited and has no state.
				device := newDevice("d1")
				device.Facts = append(device.Facts,
					fact(model.FieldName, "Hall TV", model.SourceMDNS, test.level),
					fact(model.FieldType, "tv", model.SourceMDNS, test.level))
				h := newHarness(t, device)
				h.answerWith(test.answer)
				h.askAgain(t, "d1")
				if got := strings.Join(h.suggested("d1", model.FieldName), "|"); got != test.want {
					t.Errorf("name = %q, want %q", got, test.want)
				}
				if got := h.suggested("d1", model.FieldType); got != nil {
					t.Errorf("type = %q, although it is set", got)
				}
				if got := h.store.state("d1"); got.EvidenceHash != "hash-d1" {
					t.Errorf("state = %+v", got)
				}
				// Offered or already on screen, the name is one that the user saw.
				if got := strings.Join(h.store.state("d1").ProposedNames, "|"); got != test.answer {
					t.Errorf("proposed = %q, want %q", got, test.answer)
				}
			})
		})
	}
}

func TestRememberName(t *testing.T) {
	var names []string
	for index := range maxProposedNames + 2 {
		names = rememberName(names, fmt.Sprintf("Name %d", index))
	}
	if len(names) != maxProposedNames || names[0] != "Name 2" {
		t.Errorf("names = %q", names)
	}
	earlier := slices.Clone(names)
	expectNames(t, "a repeat", rememberName(names, "name 2")[maxProposedNames-2:], "Name 11", "name 2")
	expectNames(t, "the given list", names, earlier...)
}

func TestPromptAsksForAnotherName(t *testing.T) {
	request := oneDevice()
	for _, rejected := range [][]string{nil, {"@/etc/passwd"}} {
		request.Devices[0].RejectedNames = rejected
		prompt, err := buildPrompt(request, false)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(prompt, againInstruction); got != (rejected != nil) {
			t.Errorf("%q: asks for another name: %v", rejected, got)
		}
		if strings.Contains(prompt, "@") {
			t.Error("a rejected name can refer to a file")
		}
	}
}

// A name that an ordinary run held back was never offered, so asking again can.
func TestAskingAgainOffersAHeldBackName(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		device := newDevice("d1")
		device.Facts = append(device.Facts, fact(model.FieldName, "Typed by me", model.SourceUser, model.LevelYours))
		h := newHarness(t, device)
		h.answerWith("Den TV")
		h.runNow(t)
		expectNames(t, "offered by the run", h.suggested("d1", model.FieldName))
		expectNames(t, "stored", h.store.state("d1").ProposedNames)

		expectNames(t, "rejected", h.askAgain(t, "d1"))
		expectNames(t, "offered", h.suggested("d1", model.FieldName), "Den TV")
		expectNames(t, "stored", h.store.state("d1").ProposedNames, "Den TV")
	})
}
