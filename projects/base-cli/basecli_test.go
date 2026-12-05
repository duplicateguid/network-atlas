package basecli

import (
	"bytes"
	"errors"
	"fmt"
	"testing"

	"github.com/spf13/cobra"
)

func TestNew_BuiltinCommands(t *testing.T) {
	tests := []struct {
		name         string
		opts         Options
		wantVersion  bool
		wantComplete bool
		wantUpdate   bool
	}{
		{
			name:         "default options add all three builtins",
			opts:         Options{Use: "mycli"},
			wantVersion:  true,
			wantComplete: true,
			wantUpdate:   true,
		},
		{
			name:         "omit flags suppress version and completion",
			opts:         Options{Use: "mycli", OmitVersionCommand: true, OmitCompletionCommand: true},
			wantVersion:  false,
			wantComplete: false,
			wantUpdate:   true,
		},
		{
			name:         "Update.Disabled suppresses the update command even without OmitUpdateCommand",
			opts:         Options{Use: "mycli", Update: UpdateOptions{Disabled: true}},
			wantVersion:  true,
			wantComplete: true,
			wantUpdate:   false,
		},
		{
			name:         "OmitUpdateCommand suppresses it while update stays enabled",
			opts:         Options{Use: "mycli", OmitUpdateCommand: true},
			wantVersion:  true,
			wantComplete: true,
			wantUpdate:   false,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			// Use a fake updater so no real network call is ever attempted
			// even when the update command is expected to be present.
			tt.opts.Update.Updater = &fakeUpdater{}
			root := New(tt.opts)
			if got := hasSubcommand(root, CommandVersion); got != tt.wantVersion {
				t.Errorf("version command present = %v, want %v", got, tt.wantVersion)
			}
			if got := hasSubcommand(root, CommandCompletion); got != tt.wantComplete {
				t.Errorf("completion command present = %v, want %v", got, tt.wantComplete)
			}
			if got := hasSubcommand(root, CommandUpdate); got != tt.wantUpdate {
				t.Errorf("update command present = %v, want %v", got, tt.wantUpdate)
			}
		})
	}
}

func hasSubcommand(root *cobra.Command, name string) bool {
	for _, c := range root.Commands() {
		if c.Name() == name {
			return true
		}
	}
	return false
}

func TestNew_AddsCustomCommands(t *testing.T) {
	custom := &cobra.Command{Use: "custom", Run: func(*cobra.Command, []string) {}}
	root := New(Options{
		Use:      "mycli",
		Update:   UpdateOptions{Disabled: true},
		Commands: []*cobra.Command{custom},
	})
	if !hasSubcommand(root, "custom") {
		t.Error("custom command was not added to root")
	}
}

func TestNew_EnableVersionFlag(t *testing.T) {
	tests := []struct {
		name    string
		enabled bool
		want    string
	}{
		{"disabled leaves root.Version empty", false, ""},
		{"enabled stamps root.Version from Build", true, "9.9.9"},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			root := New(Options{
				Use:               "mycli",
				Update:            UpdateOptions{Disabled: true},
				EnableVersionFlag: tt.enabled,
				Build:             BuildInfo{Version: "9.9.9"},
			})
			if root.Version != tt.want {
				t.Errorf("root.Version = %q, want %q", root.Version, tt.want)
			}
		})
	}
}

func TestPersistentPreRunE_SetupOrdering(t *testing.T) {
	tests := []struct {
		name         string
		beforeUpdate bool
	}{
		{"setup runs after auto-update by default", false},
		{"setup runs before auto-update when BeforeUpdate is set", true},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			var order []string
			fake := &fakeUpdater{checkErrVal: nil}
			a := &app{opts: Options{
				Use: "mycli",
				Setup: Hook{
					BeforeUpdate: tt.beforeUpdate,
					Run: func(cmd *cobra.Command, args []string) error {
						order = append(order, "setup")
						return nil
					},
				},
				Update: UpdateOptions{Updater: fake},
			}.normalize()}
			a.updater = fake
			// Wrap CheckAndUpdate to record ordering without applying an
			// update.
			trackedUpdater := &trackingUpdater{fakeUpdater: fake, order: &order}
			a.updater = trackedUpdater

			cmd := &cobra.Command{Use: "leaf"}
			if err := a.persistentPreRunE(cmd, nil); err != nil {
				t.Fatalf("persistentPreRunE() error = %v", err)
			}

			want := []string{"update", "setup"}
			if tt.beforeUpdate {
				want = []string{"setup", "update"}
			}
			if len(order) != len(want) {
				t.Fatalf("order = %v, want %v", order, want)
			}
			for i := range want {
				if order[i] != want[i] {
					t.Errorf("order = %v, want %v", order, want)
				}
			}
		})
	}
}

// trackingUpdater wraps fakeUpdater to record when CheckAndUpdate runs,
// alongside the setup hook's own recording, so ordering can be asserted.
type trackingUpdater struct {
	*fakeUpdater
	order *[]string
}

func (t *trackingUpdater) CheckAndUpdate(currentVersion string) (string, error) {
	*t.order = append(*t.order, "update")
	return t.fakeUpdater.CheckAndUpdate(currentVersion)
}

func TestRunSetup(t *testing.T) {
	tests := []struct {
		name    string
		hook    Hook
		cmd     *cobra.Command
		wantRun bool
		wantErr bool
	}{
		{
			name:    "nil Run is a no-op",
			hook:    Hook{},
			cmd:     &cobra.Command{Use: "leaf"},
			wantRun: false,
		},
		{
			name:    "Run is invoked when not exempt",
			hook:    Hook{Run: func(*cobra.Command, []string) error { return nil }},
			cmd:     &cobra.Command{Use: "leaf"},
			wantRun: true,
		},
		{
			name: "exempt command skips Run",
			hook: Hook{
				Run:    func(*cobra.Command, []string) error { return errors.New("should not run") },
				Exempt: Exemption{Commands: []string{"leaf"}, AnyDepth: true},
			},
			cmd:     &cobra.Command{Use: "leaf"},
			wantRun: false,
		},
		{
			name:    "Run error propagates",
			hook:    Hook{Run: func(*cobra.Command, []string) error { return errors.New("boom") }},
			cmd:     &cobra.Command{Use: "leaf"},
			wantRun: true,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			ran := false
			hook := tt.hook
			if hook.Run != nil {
				inner := hook.Run
				hook.Run = func(cmd *cobra.Command, args []string) error {
					ran = true
					return inner(cmd, args)
				}
			}
			a := &app{opts: Options{Use: "mycli", Setup: hook}.normalize()}
			err := a.runSetup(tt.cmd, nil)
			if (err != nil) != tt.wantErr {
				t.Fatalf("runSetup() error = %v, wantErr %v", err, tt.wantErr)
			}
			if ran != tt.wantRun {
				t.Errorf("Run invoked = %v, want %v", ran, tt.wantRun)
			}
		})
	}
}

func TestRunAutoUpdate(t *testing.T) {
	t.Run("nil updater is a no-op", func(t *testing.T) {
		a := &app{opts: Options{Use: "mycli"}.normalize()}
		a.runAutoUpdate(&cobra.Command{Use: "leaf"}) // must not panic
	})

	t.Run("exempt command skips the update check", func(t *testing.T) {
		fake := &fakeUpdater{checkErrVal: errors.New("should not be called")}
		a := &app{opts: Options{Use: "mycli", Update: UpdateOptions{
			Updater: fake,
			Exempt:  Exemption{Commands: []string{"leaf"}, AnyDepth: true},
		}}.normalize()}
		a.updater = fake
		a.runAutoUpdate(&cobra.Command{Use: "leaf"})
		if fake.checkCalledWith != "" {
			t.Error("CheckAndUpdate should not have been called for an exempt command")
		}
	})

	t.Run("non-ErrUpdateApplied result does not trigger reexec", func(t *testing.T) {
		fake := &fakeUpdater{checkErrVal: nil}
		reexecCalled := false
		a := &app{opts: Options{Use: "mycli", Update: UpdateOptions{
			Updater: fake,
			Reexec:  func(string) error { reexecCalled = true; return nil },
		}}.normalize()}
		a.updater = fake
		a.runAutoUpdate(&cobra.Command{Use: "leaf"})
		if reexecCalled {
			t.Error("reexec should not run when no update was applied")
		}
	})

	t.Run("ErrUpdateApplied triggers release notes and reexec", func(t *testing.T) {
		fake := &fakeUpdater{
			checkTag:    "v1.2.3",
			checkErrVal: ErrUpdateApplied,
			bodyByTag:   map[string]string{"v1.2.3": "release notes body"},
		}
		reexecCalled := false
		var errBuf bytes.Buffer
		a := &app{opts: Options{Use: "mycli", Err: &errBuf, Update: UpdateOptions{
			Updater: fake,
			Reexec:  func(string) error { reexecCalled = true; return nil },
		}}.normalize()}
		a.updater = fake
		a.runAutoUpdate(&cobra.Command{Use: "leaf"})
		if !reexecCalled {
			t.Error("reexec should run once an update was applied")
		}
		if !bytes.Contains(errBuf.Bytes(), []byte("release notes body")) {
			t.Errorf("expected release notes body in output, got %q", errBuf.String())
		}
	})
}

func TestReexec(t *testing.T) {
	t.Run("executable error is warned about and does not call reexecFn", func(t *testing.T) {
		reexecCalled := false
		var errBuf bytes.Buffer
		a := &app{opts: Options{Use: "mycli", Err: &errBuf, Update: UpdateOptions{
			Executable: func() (string, error) { return "", fmt.Errorf("no exe") },
			Reexec:     func(string) error { reexecCalled = true; return nil },
		}}.normalize()}
		a.reexec()
		if reexecCalled {
			t.Error("reexecFn should not be called when Executable() errors")
		}
		if !bytes.Contains(errBuf.Bytes(), []byte("could not determine executable path")) {
			t.Errorf("expected a warning about the executable path, got %q", errBuf.String())
		}
	})

	t.Run("reexecFn error is warned about", func(t *testing.T) {
		var errBuf bytes.Buffer
		a := &app{opts: Options{Use: "mycli", Err: &errBuf, Update: UpdateOptions{
			Executable: func() (string, error) { return "/bin/mycli", nil },
			Reexec:     func(string) error { return fmt.Errorf("exec failed") },
		}}.normalize()}
		a.reexec()
		if !bytes.Contains(errBuf.Bytes(), []byte("could not re-exec")) {
			t.Errorf("expected a warning about re-exec failure, got %q", errBuf.String())
		}
	})

	t.Run("success calls the injected reexecFn with the resolved path", func(t *testing.T) {
		var gotPath string
		a := &app{opts: Options{Use: "mycli", Update: UpdateOptions{
			Executable: func() (string, error) { return "/bin/mycli", nil },
			Reexec:     func(p string) error { gotPath = p; return nil },
		}}.normalize()}
		a.reexec()
		if gotPath != "/bin/mycli" {
			t.Errorf("reexecFn called with %q, want %q", gotPath, "/bin/mycli")
		}
	})
}

func TestUpdateVersion(t *testing.T) {
	tests := []struct {
		name              string
		useReleaseVersion bool
		build             BuildInfo
		want              string
	}{
		{
			name:              "defaults to Version",
			useReleaseVersion: false,
			build:             BuildInfo{Version: "1.0.0", ReleaseVersion: "2.0.0"},
			want:              "1.0.0",
		},
		{
			name:              "UseReleaseVersion switches to ReleaseVersion",
			useReleaseVersion: true,
			build:             BuildInfo{Version: "1.0.0", ReleaseVersion: "2.0.0"},
			want:              "2.0.0",
		},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			a := &app{opts: Options{
				Use:    "mycli",
				Build:  tt.build,
				Update: UpdateOptions{UseReleaseVersion: tt.useReleaseVersion},
			}.normalize()}
			if got := a.updateVersion(); got != tt.want {
				t.Errorf("updateVersion() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPrintReleaseNotes(t *testing.T) {
	t.Run("fetch error is warned about", func(t *testing.T) {
		var errBuf bytes.Buffer
		fake := &fakeUpdater{bodyErr: fmt.Errorf("fetch failed")}
		a := &app{opts: Options{Use: "mycli", Err: &errBuf}.normalize()}
		a.updater = fake
		a.printReleaseNotes("v1.0.0")
		if !bytes.Contains(errBuf.Bytes(), []byte("could not fetch release notes")) {
			t.Errorf("expected a fetch-error warning, got %q", errBuf.String())
		}
	})

	t.Run("empty body prints nothing", func(t *testing.T) {
		var errBuf bytes.Buffer
		fake := &fakeUpdater{bodyByTag: map[string]string{}}
		a := &app{opts: Options{Use: "mycli", Err: &errBuf}.normalize()}
		a.updater = fake
		a.printReleaseNotes("v1.0.0")
		if errBuf.Len() != 0 {
			t.Errorf("expected no output for an empty release body, got %q", errBuf.String())
		}
	})

	t.Run("non-empty body is printed with the tag", func(t *testing.T) {
		var errBuf bytes.Buffer
		fake := &fakeUpdater{bodyByTag: map[string]string{"v1.0.0": "notes here"}}
		a := &app{opts: Options{Use: "mycli", Err: &errBuf}.normalize()}
		a.updater = fake
		a.printReleaseNotes("v1.0.0")
		if !bytes.Contains(errBuf.Bytes(), []byte("notes here")) || !bytes.Contains(errBuf.Bytes(), []byte("v1.0.0")) {
			t.Errorf("expected output to contain both the tag and body, got %q", errBuf.String())
		}
	})
}
