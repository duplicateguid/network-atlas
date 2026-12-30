package agentcli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// copilot keeps every prompt and answer in its home directory, and reads the
// settings, skills, agents, hooks and MCP servers of the user from there. So
// each call gets a home of its own, which is deleted afterwards. It holds only
// which accounts are signed in; no token is read into it.

const (
	copilotHomeVariable = "COPILOT_HOME"
	// copilotState is the file in which copilot records, among other things, the
	// signed-in accounts.
	copilotState = "config.json"
)

var (
	// jsonComment and jsonLastComma find what JSON does not allow and copilot
	// does. Both also match strings, which are kept.
	jsonComment   = regexp.MustCompile(`"(?:\\.|[^"\\])*"|//[^\n]*|/\*(?s:.*?)\*/`)
	jsonLastComma = regexp.MustCompile(`"(?:\\.|[^"\\])*"|,\s*[}\]]`)
)

// account is what copilot records of a signed-in account. It holds no token.
type account struct {
	Host        string `json:"host"`
	Login       string `json:"login"`
	Kind        string `json:"kind,omitempty"`
	DerivedFrom string `json:"derivedFrom,omitempty"`
}

// signIn is everything that is copied into the home of a call.
type signIn struct {
	Accounts []account `json:"loggedInUsers,omitempty"`
	Last     *account  `json:"lastLoggedInUser,omitempty"`
}

// userCopilotHome is the home directory that the user's copilot uses.
func userCopilotHome() (string, error) {
	if home := os.Getenv(copilotHomeVariable); home != "" {
		return filepath.Abs(home)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".copilot"), nil
}

// signedIn reads which accounts the user signed in with. There are none when
// copilot has recorded nothing yet.
func signedIn() (signIn, error) {
	var result signIn
	home, err := userCopilotHome()
	if err != nil {
		return result, err
	}
	data, err := os.ReadFile(filepath.Join(home, copilotState))
	if errors.Is(err, fs.ErrNotExist) {
		return result, nil
	}
	if err != nil {
		return result, fmt.Errorf("reading the signed-in accounts of copilot: %w", err)
	}
	if err := json.Unmarshal(plainJSON(data), &result); err != nil {
		// The error could quote the file, which may hold secrets.
		return signIn{}, errors.New("the signed-in accounts of copilot cannot be read: " + copilotState + " is not valid")
	}
	return result, nil
}

// makeCopilotHome makes a private home directory for one call.
func makeCopilotHome(dir string) error {
	accounts, err := signedIn()
	if err != nil {
		return err
	}
	data, err := json.Marshal(accounts)
	if err != nil {
		return err
	}
	if err := os.Mkdir(dir, privateDir); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, copilotState), data, privateFile)
}

// plainJSON removes comments and commas after the last element.
func plainJSON(data []byte) []byte {
	if strings.TrimSpace(string(data)) == "" {
		return []byte("{}")
	}
	data = jsonComment.ReplaceAllFunc(data, func(found []byte) []byte {
		if found[0] == '"' {
			return found
		}
		return []byte(" ")
	})
	return jsonLastComma.ReplaceAllFunc(data, func(found []byte) []byte {
		if found[0] == '"' {
			return found
		}
		return found[1:]
	})
}
