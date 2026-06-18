// Package fixtures implements deterministic, reproducible wallet sets.
//
// Given one project seed (a BIP39 mnemonic) and a manifest of named accounts,
// it derives the SAME labeled addresses on every machine and every CI run.
// That makes test fixtures stable: "alice" is always the same address, so
// assertions and on-chain expectations don't drift between developers or runs.
//
// Public addresses go to a committable lockfile (ghostki.lock.json); private
// keys go only to .env (gitignored). The seed itself comes from a secret in CI
// or a local, gitignored file in dev.
package fixtures

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ghostki/wallet"
)

const (
	// SeedEnvVar holds the project mnemonic (use a CI secret).
	SeedEnvVar = "GHOSTKI_PROJECT_SEED"
	// SeedFilePath is the local, gitignored fallback seed.
	SeedFilePath = ".ghostki/seed"
	// DefaultManifest lists the named accounts to derive (committed).
	DefaultManifest = "ghostki.json"
	// DefaultLock records the expected public addresses (committed).
	DefaultLock = "ghostki.lock.json"
)

// ManifestAccount is one named account. Index defaults to its array position,
// so a plain list of labels is enough for most projects.
type ManifestAccount struct {
	Label string  `json:"label"`
	Index *uint32 `json:"index,omitempty"`
}

// Manifest is the committed list of accounts a project wants.
type Manifest struct {
	Accounts []ManifestAccount `json:"accounts"`
}

// Resolved is a derived account. PrivateKey is never written to the lockfile.
type Resolved struct {
	Label      string `json:"label"`
	Index      uint32 `json:"index"`
	Address    string `json:"address"`
	PrivateKey string `json:"-"`
}

// Lock is the committable record of expected addresses. It carries a seed
// fingerprint (a hash, not the seed) so drift in the seed is detectable.
type Lock struct {
	SeedFingerprint string     `json:"seedFingerprint"`
	Accounts        []Resolved `json:"accounts"`
}

// LoadManifest reads and validates a manifest file.
func LoadManifest(path string) (*Manifest, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, fmt.Errorf("no manifest at %s (run `ghostki init` or create one)", path)
	}
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("invalid manifest %s: %w", path, err)
	}
	if len(m.Accounts) == 0 {
		return nil, fmt.Errorf("manifest %s has no accounts", path)
	}
	seen := map[string]bool{}
	for _, a := range m.Accounts {
		if a.Label == "" {
			return nil, fmt.Errorf("manifest has an account with an empty label")
		}
		if seen[a.Label] {
			return nil, fmt.Errorf("manifest has duplicate label %q", a.Label)
		}
		seen[a.Label] = true
	}
	return &m, nil
}

// WriteSampleManifest creates a starter manifest if one doesn't exist.
func WriteSampleManifest(path string) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s already exists", path)
	}
	sample := Manifest{Accounts: []ManifestAccount{
		{Label: "deployer"}, {Label: "alice"}, {Label: "bob"},
	}}
	data, _ := json.MarshalIndent(sample, "", "  ")
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// ResolveSeed returns the project mnemonic and where it came from. Priority:
// the env var (CI secret), then the local seed file, which is created if absent.
func ResolveSeed() (mnemonic, source string, err error) {
	if m := strings.TrimSpace(os.Getenv(SeedEnvVar)); m != "" {
		return m, "env:" + SeedEnvVar, nil
	}
	data, err := os.ReadFile(SeedFilePath)
	if err == nil {
		return strings.TrimSpace(string(data)), SeedFilePath, nil
	}
	if !os.IsNotExist(err) {
		return "", "", err
	}
	m, err := wallet.NewMnemonic(wallet.DefaultEntropyBits)
	if err != nil {
		return "", "", err
	}
	if err := os.MkdirAll(filepath.Dir(SeedFilePath), 0o700); err != nil {
		return "", "", err
	}
	if err := os.WriteFile(SeedFilePath, []byte(m+"\n"), 0o600); err != nil {
		return "", "", err
	}
	return m, SeedFilePath + " (created)", nil
}

// Derive resolves every manifest account against the seed.
func Derive(m *Manifest, mnemonic string) ([]Resolved, error) {
	out := make([]Resolved, 0, len(m.Accounts))
	for i, a := range m.Accounts {
		idx := uint32(i)
		if a.Index != nil {
			idx = *a.Index
		}
		acct, err := wallet.Derive(mnemonic, idx)
		if err != nil {
			return nil, fmt.Errorf("derive %q: %w", a.Label, err)
		}
		out = append(out, Resolved{
			Label: a.Label, Index: idx,
			Address: acct.Address, PrivateKey: acct.PrivateKey,
		})
	}
	return out, nil
}

// Fingerprint is a one-way hash of the seed — safe to commit, lets us detect a
// changed seed without ever storing the seed itself.
func Fingerprint(mnemonic string) string {
	h := sha256.Sum256([]byte(mnemonic))
	return "0x" + hex.EncodeToString(h[:8])
}

// Write saves the lockfile (public addresses only).
func (l *Lock) Write(path string) error {
	data, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// LoadLock reads an existing lockfile.
func LoadLock(path string) (*Lock, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var l Lock
	if err := json.Unmarshal(data, &l); err != nil {
		return nil, fmt.Errorf("invalid lockfile %s: %w", path, err)
	}
	return &l, nil
}

// Verify checks that a freshly derived set matches this committed lock. A
// mismatch means the seed or manifest changed — exactly what CI should catch.
func (l *Lock) Verify(derived *Lock) error {
	have := map[string]string{}
	for _, a := range l.Accounts {
		have[a.Label] = a.Address
	}
	for _, a := range derived.Accounts {
		got, ok := have[a.Label]
		if !ok {
			return fmt.Errorf("account %q is in the manifest but not the lockfile (re-run `ghostki sync`)", a.Label)
		}
		if got != a.Address {
			return fmt.Errorf("account %q drift: lockfile %s, derived %s — seed or manifest changed", a.Label, got, a.Address)
		}
	}
	if l.SeedFingerprint != derived.SeedFingerprint {
		return fmt.Errorf("seed fingerprint drift: lockfile %s, current %s", l.SeedFingerprint, derived.SeedFingerprint)
	}
	return nil
}
