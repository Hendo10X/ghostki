// Package envfile injects burner credentials into a project's .env and scrubs
// them out again on burn — so a dead key never lingers in your repo.
package envfile

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

// markerPrefix tags every block Ghostki writes so it can find and remove it.
const markerPrefix = "# Ghostki burner:"

// VarName returns the env var name for a field of a labeled burner, e.g.
// label "alice", field "PRIVATE_KEY" -> GHOSTKI_ALICE_PRIVATE_KEY.
func VarName(label, field string) string {
	clean := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z':
			return r - 32 // upper
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		default:
			return '_'
		}
	}, label)
	return fmt.Sprintf("GHOSTKI_%s_%s", clean, field)
}

// Inject appends a labeled credential block for a burner.
func Inject(path, label, address, privKey string) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()

	block := fmt.Sprintf("\n%s %s (%s)\n%s=%s\n%s=%s\n",
		markerPrefix, label, address,
		VarName(label, "ADDRESS"), address,
		VarName(label, "PRIVATE_KEY"), privKey,
	)
	_, err = f.WriteString(block)
	return err
}

// Scrub removes a burner's block from the .env file. It matches the marker
// comment for the label and drops it plus the two var lines that follow, and
// as a safety net removes any remaining line containing the private key.
func Scrub(path, label, privKey string) error {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}

	marker := fmt.Sprintf("%s %s ", markerPrefix, label)
	addrVar := VarName(label, "ADDRESS") + "="
	keyVar := VarName(label, "PRIVATE_KEY") + "="

	var out []string
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, marker):
			continue
		case strings.HasPrefix(trimmed, addrVar):
			continue
		case strings.HasPrefix(trimmed, keyVar):
			continue
		case privKey != "" && strings.Contains(line, privKey):
			continue
		default:
			out = append(out, line)
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}

	// Collapse the leading blank line each block left behind.
	cleaned := strings.TrimRight(strings.Join(out, "\n"), "\n") + "\n"
	return os.WriteFile(path, []byte(cleaned), 0o600)
}
