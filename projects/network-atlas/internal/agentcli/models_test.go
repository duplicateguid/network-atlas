package agentcli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const acpSession = "0cb916db-26aa-40f2-86b5-1ba81b225fd2"

// listing is a fake copilot that answers over ACP with these models, after
// messages that are no answer, and then stays.
func listing(models string) string {
	return `read -r initialize; read -r session
printf '%s\n%s\n' "$initialize" "$session" > "$HOME/requests"
/bin/mkdir -p "$COPILOT_HOME/session-state/` + acpSession + `"
echo 'not JSON'
echo '{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":1}}'
echo '{"jsonrpc":"2.0","id":2,"method":"fs/read_text_file","params":{}}'
echo '{"jsonrpc":"2.0","method":"session/update","params":{}}'
echo '{"jsonrpc":"2.0","id":2,"result":{"sessionId":"` + acpSession + `","models":{"availableModels":[` + models + `]}}}'
` + hang
}

const twoModels = `{"modelId":"auto","name":"Auto"},{"modelId":"gpt-9","name":" "},{"modelId":"gpt-9","name":"Again"},{"modelId":"--bad","name":"Bad"}`

func fallbackIDs() []string { return ids(model.ModelList{Models: copilotFallback}) }

func TestClaudeModelsAreAliases(t *testing.T) {
	m := newMachine(t)
	m.install(Claude, sayOK)
	service := New(using(Copilot, ""))
	list, err := service.Models(t.Context(), string(Claude), true)
	if err != nil {
		t.Fatal(err)
	}
	expectList(t, list, model.ModelsFromCLI, ClaudeDefault, "haiku", "sonnet", "opus")
	if m.starts(Claude) != 0 {
		t.Error("the CLI was started")
	}
}

func TestModelsRefusals(t *testing.T) {
	newMachine(t)
	if _, err := New(using(Claude, "")).Models(t.Context(), "other", false); !errors.Is(err, model.ErrInvalid) {
		t.Errorf("unknown: %v", err)
	}
	if _, err := New(&fakeSettings{err: errTest}).Models(t.Context(), string(Claude), false); !errors.Is(err, errTest) {
		t.Errorf("settings: %v", err)
	}
	misconfigured := New(using("other", ""))
	if _, err := misconfigured.Models(t.Context(), "", false); !errors.Is(err, model.ErrInvalid) {
		t.Errorf("misconfigured: %v", err)
	}
	if _, err := misconfigured.Models(t.Context(), string(Claude), false); err != nil {
		t.Errorf("named: %v", err)
	}
}

func TestCopilotModelsAreReadOverACP(t *testing.T) {
	m := newMachine(t)
	m.install(Copilot, listing(twoModels))
	service := New(using(Copilot, ""))
	at := newClock(service)
	list, err := service.Models(t.Context(), "", false)
	if err != nil {
		t.Fatal(err)
	}
	expectList(t, list, model.ModelsFromCLI, "auto", "gpt-9")
	if list.Models[1].Name != "gpt-9" {
		t.Errorf("name = %q", list.Models[1].Name)
	}
	arguments := m.arguments(Copilot)
	if arguments[0] != "--acp" || !slices.Contains(arguments, "--available-tools="+noSuchTool) ||
		slices.Contains(arguments, promptFlag) {
		t.Errorf("arguments = %q", arguments)
	}
	requests := strings.Split(strings.TrimSpace(m.readHome("requests")), "\n")
	var opened struct {
		Method string
		Params struct {
			CWD        string
			MCPServers []string
		}
	}
	if err := json.Unmarshal([]byte(requests[1]), &opened); err != nil {
		t.Fatal(err)
	}
	if opened.Method != "session/new" || opened.Params.CWD != m.directory(Copilot) || opened.Params.MCPServers == nil {
		t.Errorf("request = %+v", opened)
	}
	m.expectCleanTemp()

	// The list is kept for an hour.
	at.at = at.at.Add(listLifetime - time.Second)
	if _, err := service.Models(t.Context(), "", false); err != nil || m.starts(Copilot) != 1 {
		t.Errorf("%d starts, %v", m.starts(Copilot), err)
	}
	at.at = at.at.Add(time.Second)
	if _, err := service.Models(t.Context(), "", false); err != nil || m.starts(Copilot) != 2 {
		t.Errorf("%d starts, %v", m.starts(Copilot), err)
	}
	if _, err := service.Models(t.Context(), "", true); err != nil || m.starts(Copilot) != 3 {
		t.Errorf("%d starts, %v", m.starts(Copilot), err)
	}
}

func (m machine) readHome(name string) string {
	m.t.Helper()
	data, err := os.ReadFile(filepath.Join(m.home, name))
	if err != nil {
		m.t.Fatal(err)
	}
	return string(data)
}

func TestFailedRefreshIsLabelled(t *testing.T) {
	for name, script := range map[string]string{
		"exit":            "echo 'not signed in' >&2; exit 1",
		"error answer":    `read -r a; read -r b; echo '{"id":2,"error":{"message":"Authentication required"}}'`,
		"no usable model": listing(`{"modelId":"--bad","name":"Bad"}`),
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			m.install(Copilot, script)
			settings := using(Copilot, "")
			service := New(settings)
			at := newClock(service)
			list, err := service.Models(t.Context(), "", false)
			if err != nil {
				t.Fatal(err)
			}
			expectList(t, list, model.ModelsFromFallback, fallbackIDs()...)
			// It is not tried again on every look at the list.
			if _, _ = service.Models(t.Context(), "", false); m.starts(Copilot) != 1 {
				t.Errorf("%d starts", m.starts(Copilot))
			}
			m.install(Copilot, listing(twoModels))
			at.at = at.at.Add(listRetry)
			list, _ = service.Models(t.Context(), "", false)
			expectList(t, list, model.ModelsFromCLI, "auto", "gpt-9")

			m.install(Copilot, script)
			at.at = at.at.Add(time.Minute)
			list, err = service.Models(t.Context(), "", true)
			if err != nil {
				t.Fatal(err)
			}
			expectList(t, list, model.ModelsFromStale, "auto", "gpt-9")
			settings.value.Enabled = false
			list, _ = service.Models(t.Context(), "", false)
			expectList(t, list, model.ModelsFromStale, "auto", "gpt-9")
		})
	}
}

func TestCopilotIsMissing(t *testing.T) {
	newMachine(t)
	list, err := New(using(Copilot, "")).Models(t.Context(), "", true)
	if err != nil {
		t.Fatal(err)
	}
	expectList(t, list, model.ModelsFromFallback, fallbackIDs()...)
}

func TestListingThatTakesTooLong(t *testing.T) {
	m := newMachine(t)
	m.install(Copilot, hang)
	service := New(using(Copilot, ""))
	service.listTimeout = 200 * time.Millisecond
	list, err := service.Models(t.Context(), "", true)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("refresh: %v", err)
	}
	expectList(t, list, model.ModelsFromFallback, fallbackIDs()...)

	service = New(using(Copilot, ""))
	service.listTimeout = 200 * time.Millisecond
	if _, err := service.Models(t.Context(), "", false); err != nil {
		t.Errorf("unasked: %v", err)
	}
	m.expectCleanTemp()
}

// released is the file that lets a held listing go on.
const released = "released"

// held is a fake copilot that lists its models once release is called.
func held(models string) string {
	return `while [ ! -e "$HOME/` + released + `" ]; do /bin/sleep 0.01; done
` + listing(models)
}

func (m machine) release() { m.write(released, "") }

func TestWaitingForTheListingInFlight(t *testing.T) {
	m := newMachine(t)
	service := New(using(Copilot, ""))
	run := &listingRun{done: make(chan struct{})}
	service.catalogue.running = run
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	for _, refresh := range []bool{false, true} {
		if _, err := service.Models(cancelled, "", refresh); !errors.Is(err, context.Canceled) {
			t.Errorf("refresh %t: %v", refresh, err)
		}
	}
	waiting, stop := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer stop()
	if _, err := service.Models(waiting, "", false); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("waiting: %v", err)
	}
	// The one in flight ran out of time, which a refresh is told of.
	run.err = context.DeadlineExceeded
	close(run.done)
	if _, err := service.Models(t.Context(), "", true); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("refresh: %v", err)
	}
	if _, err := service.Models(t.Context(), "", false); err != nil {
		t.Errorf("unasked: %v", err)
	}
	if m.starts(Copilot) != 0 {
		t.Error("another listing was started")
	}
}

func TestCancelledCallerDoesNotStopTheListing(t *testing.T) {
	m := newMachine(t)
	m.install(Copilot, held(twoModels))
	service := New(using(Copilot, ""))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go cancelOnceStarted(ctx, cancel, m)
	if _, err := service.Models(ctx, "", false); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	m.release()
	list, err := service.Models(t.Context(), "", false)
	if err != nil {
		t.Fatal(err)
	}
	expectList(t, list, model.ModelsFromCLI, "auto", "gpt-9")
	if got := m.starts(Copilot); got != 1 {
		t.Errorf("%d starts", got)
	}
	m.expectCleanTemp()
}

// cancelOnceStarted gives up when copilot runs.
func cancelOnceStarted(ctx context.Context, cancel context.CancelFunc, m machine) {
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if m.starts(Copilot) > 0 {
			cancel()
			return
		}
		<-ticker.C
	}
}

func TestConcurrentCallersStartOneListing(t *testing.T) {
	m := newMachine(t)
	m.install(Copilot, held(twoModels))
	service := New(using(Copilot, ""))
	var callers sync.WaitGroup
	for range 5 {
		callers.Go(func() {
			list, err := service.Models(t.Context(), "", false)
			if err != nil {
				t.Error(err)
			}
			expectList(t, list, model.ModelsFromCLI, "auto", "gpt-9")
		})
	}
	m.release()
	callers.Wait()
	if got := m.starts(Copilot); got != 1 {
		t.Errorf("%d starts", got)
	}
}
