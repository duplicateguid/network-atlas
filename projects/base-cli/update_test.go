package basecli

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestForceUpdate_NonFatalFailure(t *testing.T) {
	tests := []struct {
		name            string
		nonFatalFailure bool
		forceErr        error
		wantErr         bool
		wantOut         string
		wantErrOut      string
	}{
		{
			name:            "success, non-fatal unset",
			nonFatalFailure: false,
			forceErr:        nil,
			wantErr:         false,
			wantOut:         "Already up to date.\n",
		},
		{
			name:            "success, non-fatal set",
			nonFatalFailure: true,
			forceErr:        nil,
			wantErr:         false,
			wantOut:         "Already up to date.\n",
		},
		{
			name:            "failure, non-fatal unset returns the error",
			nonFatalFailure: false,
			forceErr:        errors.New("boom"),
			wantErr:         true,
		},
		{
			name:            "failure, non-fatal set reports on stderr and succeeds",
			nonFatalFailure: true,
			forceErr:        errors.New("boom"),
			wantErr:         false,
			wantErrOut:      "update failed: boom\n",
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			opts := Options{
				Use: "mycli",
				Update: UpdateOptions{
					Updater:         &fakeUpdater{forceErrVal: tt.forceErr},
					NonFatalFailure: tt.nonFatalFailure,
				},
			}
			root := New(opts)

			var out, errOut bytes.Buffer
			root.SetOut(&out)
			root.SetErr(&errOut)
			root.SetArgs([]string{CommandUpdate})

			err := root.Execute()
			if (err != nil) != tt.wantErr {
				t.Fatalf("Execute() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				if err == nil || !strings.Contains(err.Error(), "update failed: boom") {
					t.Errorf("error = %v, want it to contain %q", err, "update failed: boom")
				}
				return
			}
			if got := out.String(); got != tt.wantOut {
				t.Errorf("stdout = %q, want %q", got, tt.wantOut)
			}
			if got := errOut.String(); got != tt.wantErrOut {
				t.Errorf("stderr = %q, want %q", got, tt.wantErrOut)
			}
		})
	}
}
