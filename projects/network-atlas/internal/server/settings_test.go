package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
	"udit.ca/network-atlas/internal/schedule"
)

const (
	settingsRoute = "/api/settings"
	subnetsRoute  = "/api/subnets"
	enrichRoute   = "/api/enrich"
	modelsRoute   = "/api/ai/models"
	testBody      = `{"action":"test"}`
)

// answers are the parts of the API fixture for the routes tested here.
type answers struct {
	Settings model.Settings             `json:"settings"`
	Models   model.ModelList            `json:"models"`
	Check    model.CLICheck             `json:"check"`
	Requests map[string]json.RawMessage `json:"requests"`
}

func loadAnswers(t *testing.T) answers {
	t.Helper()
	var result answers
	if err := json.Unmarshal(fixtureData(t), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestSettingsAnswerTheFixture(t *testing.T) {
	e, want := newEditing(t), loadAnswers(t)
	e.settings.settings = want.Settings
	sameJSON(t, "settings", get(t, e.h, settingsRoute))

	body := string(want.Requests["patchSettings"])
	recorder := send(t, e.h, pageRequest(http.MethodPatch, settingsRoute, body), http.StatusOK)
	sameJSON(t, "settings", recorder.Body.Bytes())
	patch := e.settings.patches[0]
	if *patch.Schedule.SweepIntervalMinutes != 60 || *patch.AI.CLI != "copilot" || e.scheduler.reloads != 1 {
		t.Errorf("stored %+v, %d reloads", patch, e.scheduler.reloads)
	}
	e.expectEvents(t, model.EventAIStatus)
}

func TestScheduleSettingsPublishNoAIStatus(t *testing.T) {
	e := newEditing(t)
	sendFor[model.Settings](t, e, http.MethodPatch, settingsRoute, `{"schedule":{"inventoryAt":""}}`)
	e.expectEvents(t)
}

func TestFullMACIsNoSetting(t *testing.T) {
	e := newEditing(t)
	for _, name := range []string{"fullMac", "full_mac"} {
		body := `{"ai":{"send":{"names":true,"services":true,"` + name + `":true}}}`
		send(t, e.h, pageRequest(http.MethodPatch, settingsRoute, body), http.StatusBadRequest)
	}
	if len(e.settings.patches) != 0 {
		t.Error("the setting was stored")
	}
}

func TestApproveSubnet(t *testing.T) {
	for _, test := range []struct {
		cidr     string
		status   int
		approved []string
	}{
		{"192.168.60.0/24", http.StatusOK, []string{"192.168.60.0/24"}},
		{"192.168.60.7/24", http.StatusOK, []string{"192.168.60.0/24"}},
		{"192.168.61.0/24", http.StatusUnprocessableEntity, nil},
		{"192.168.0.0/16", http.StatusUnprocessableEntity, nil},
		{"203.0.113.0/24", http.StatusUnprocessableEntity, nil},
		{"fd00::/64", http.StatusUnprocessableEntity, nil},
		{"192.168.60.0", http.StatusBadRequest, nil},
		{"", http.StatusBadRequest, nil},
	} {
		e := newEditing(t)
		send(t, e.h, pageRequest(http.MethodPost, subnetsRoute, `{"cidr":"`+test.cidr+`"}`), test.status)
		if !reflect.DeepEqual(e.settings.approved, test.approved) || e.scheduler.reloads != len(test.approved) {
			t.Errorf("%q: approved %q, %d reloads", test.cidr, e.settings.approved, e.scheduler.reloads)
		}
		if len(e.scheduler.scanned) != 0 {
			t.Errorf("%q: started a scan", test.cidr)
		}
	}
}

func TestScanNow(t *testing.T) {
	e := newEditing(t)
	run := sendFor[model.ScanRun](t, e, http.MethodPost, "/api/scans", `{"tier":"inventory"}`)
	if run.Tier != model.TierInventory || run.Status != model.ScanRunning {
		t.Errorf("answered %+v", run)
	}
}

func TestEnrich(t *testing.T) {
	e, want := newEditing(t), loadAnswers(t)
	e.cli.check = want.Check
	e.queue.status.Preview = &model.EnrichRequest{}
	status := sendFor[model.AIStatus](t, e, http.MethodPost, enrichRoute, `{"action":"run"}`)
	if status.CLI == nil || status.Preview != nil || e.queue.runs != 1 {
		t.Errorf("answered %+v after %d runs", status, e.queue.runs)
	}
	recorder := send(t, e.h, pageRequest(http.MethodPost, enrichRoute, testBody), http.StatusOK)
	sameJSON(t, "check", recorder.Body.Bytes())
	send(t, e.h, pageRequest(http.MethodPost, enrichRoute, `{"action":"stop"}`), http.StatusBadRequest)
	if e.queue.runs != 1 {
		t.Errorf("%d runs", e.queue.runs)
	}
}

func TestModels(t *testing.T) {
	want := loadAnswers(t)
	for _, test := range []struct {
		query, site string
		status      int
		asked       []string
	}{
		{"", "", http.StatusOK, []string{" false"}},
		{"?cli=copilot&refresh=true", "same-origin", http.StatusOK, []string{"copilot true"}},
		{"?refresh=true", "none", http.StatusOK, []string{" true"}},
		{"?refresh=maybe", "", http.StatusBadRequest, nil},
		{"?refresh=true", "cross-site", http.StatusForbidden, nil},
		{"?refresh=1", "same-site", http.StatusForbidden, nil},
		{"", "cross-site", http.StatusOK, []string{" false"}},
	} {
		e := newEditing(t)
		e.cli.list = want.Models
		request := pageRequest(http.MethodGet, modelsRoute+test.query, "")
		if test.site != "" {
			request.Header.Set(fetchSiteHeader, test.site)
		}
		recorder := send(t, e.h, request, test.status)
		if test.status == http.StatusOK {
			sameJSON(t, "models", recorder.Body.Bytes())
		}
		if !reflect.DeepEqual(e.cli.asked, test.asked) {
			t.Errorf("%q: asked %q", test.query, e.cli.asked)
		}
	}
	e := newEditing(t)
	if body := string(get(t, e.h, modelsRoute)); !strings.Contains(body, `"models":[]`) {
		t.Errorf("no models answered %s", body)
	}
}

func TestRefusalsOfTheBackend(t *testing.T) {
	const approval = `{"cidr":"192.168.60.0/24"}`
	broken := errors.New("open /home/demo/config.yaml")
	for _, test := range []struct {
		method, target, body string
		err                  error
		fail                 func(editing, error)
		status               int
	}{
		{http.MethodPost, "/api/scans", `{"tier":"sweep"}`, model.ErrBusy, failScheduler("ScanNow"), http.StatusConflict},
		{http.MethodPost, "/api/scans", `{"tier":"listen"}`, model.ErrInvalid, failScheduler("ScanNow"), http.StatusBadRequest},
		{http.MethodPost, "/api/scans", `{"tier":"sweep"}`, schedule.ErrNotRunning, failScheduler("ScanNow"), http.StatusServiceUnavailable},
		{http.MethodPost, enrichRoute, `{"action":"run"}`, model.ErrDisabled, failRunNow, http.StatusConflict},
		{http.MethodPost, enrichRoute, `{"action":"run"}`, model.ErrBusy, failRunNow, http.StatusConflict},
		{http.MethodPost, enrichRoute, `{"action":"run"}`, model.ErrDailyLimit, failRunNow, http.StatusTooManyRequests},
		{http.MethodPost, enrichRoute, testBody, broken, failCLI, http.StatusInternalServerError},
		{http.MethodGet, modelsRoute + "?cli=other", "", model.ErrInvalid, failCLI, http.StatusBadRequest},
		{http.MethodGet, settingsRoute, "", broken, failSettings, http.StatusInternalServerError},
		{http.MethodPatch, settingsRoute, `{}`, model.ErrInvalid, failSettings, http.StatusBadRequest},
		{http.MethodPatch, settingsRoute, `{}`, broken, failScheduler("Reload"), http.StatusInternalServerError},
		{http.MethodPost, subnetsRoute, approval, model.ErrNotEligible, failSettings, http.StatusUnprocessableEntity},
		{http.MethodPost, subnetsRoute, approval, broken, failScheduler("Subnets"), http.StatusInternalServerError},
		{http.MethodPost, subnetsRoute, approval, broken, failScheduler("Reload"), http.StatusInternalServerError},
	} {
		t.Run(test.method+" "+test.target+" "+test.err.Error(), func(t *testing.T) {
			e := newEditing(t)
			test.fail(e, fmt.Errorf("while working: %w", test.err))
			recorder := send(t, e.h, pageRequest(test.method, test.target, test.body), test.status)
			if test.err == broken {
				assertFault(t, recorder, e.log, broken.Error())
				return
			}
			expectError(t, recorder, test.err)
		})
	}
}

func failScheduler(method string) func(editing, error) {
	return func(e editing, err error) { e.scheduler.failure[method] = err }
}

func failRunNow(e editing, err error)   { e.queue.refusal = err }
func failCLI(e editing, err error)      { e.cli.failure = err }
func failSettings(e editing, err error) { e.settings.failure = err }

// Settings are stored by the time that the client leaves, so the schedule must
// follow them.
func TestReloadOutlivesTheClient(t *testing.T) {
	e := newEditing(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := e.h.reload(ctx); err != nil || e.scheduler.reloads != 1 {
		t.Fatalf("%d reloads: %v", e.scheduler.reloads, err)
	}
}

// A test of the CLI takes longer than the timeouts of the server.
func TestEnrichWaitsForTheCLI(t *testing.T) {
	forEachProtocol(t, func(t *testing.T, server *streamServer) {
		origin := strings.TrimSuffix(server.url, eventsPath)
		handler := server.Config.Handler
		server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.RemoteAddr = "127.0.0.1:50000" // an in-memory connection has none
			handler.ServeHTTP(w, r)
		})
		for _, test := range []struct {
			takes  time.Duration
			status int
		}{
			{cliTimeout - time.Second, http.StatusOK},
			{cliTimeout + time.Second, http.StatusInternalServerError},
		} {
			server.backend.CLI = &fakeCLI{takes: test.takes, check: model.CLICheck{OK: true}}
			request, err := http.NewRequest(http.MethodPost, origin+enrichRoute, strings.NewReader(testBody))
			if err != nil {
				t.Fatal(err)
			}
			request.Header.Set(originHeader, origin)
			request.Header.Set(contentTypeHeader, jsonMediaType)
			response, err := server.Client().Do(request)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(response.Body)
			_ = response.Body.Close()
			if response.StatusCode != test.status {
				t.Errorf("after %s: %s %s", test.takes, response.Status, body)
			}
		}
	})
}
