// Package zk is the host-side companion to the zkVM guest in ../zkguest.
//
// It prepares the guest's private input (the seed, serialized in the exact
// format zk.Read[[]byte]() expects) and the public values a verifier checks
// (the seed fingerprint). The actual proving/verifying is performed by the
// external Ziren toolchain; this package only stages the job and computes the
// expected public output so the witness can be sanity-checked natively.
package zk

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"

	runtime "github.com/ProjectZKM/Ziren/crates/go-runtime/zkvm_runtime"
)

// ArtifactDir holds the prepared proving inputs (gitignored — input.bin is the
// raw seed and must never be committed).
const ArtifactDir = ".ghostki/zk"

// Fingerprint mirrors fixtures.Fingerprint and the guest's committed value:
// the first 8 bytes of SHA-256(seed), hex-encoded.
func Fingerprint(seed string) string {
	h := sha256.Sum256([]byte(seed))
	return "0x" + hex.EncodeToString(h[:8])
}

// PublicValues is what the guest commits and a verifier checks.
type PublicValues struct {
	SeedFingerprint string `json:"seedFingerprint"`
}

// PrepareInput serializes the private seed into the hint format the guest reads
// with zk.Read[[]byte](), and writes the expected public values alongside it.
func PrepareInput(seed string) (inputPath, publicPath string, err error) {
	if err = os.MkdirAll(ArtifactDir, 0o700); err != nil {
		return "", "", err
	}

	// MustSerializeData is build-tag-free, so it runs on the host and produces
	// exactly the bytes the guest's Read[[]byte]() will deserialize.
	input := runtime.MustSerializeData([]byte(seed))
	inputPath = filepath.Join(ArtifactDir, "input.bin")
	if err = os.WriteFile(inputPath, input, 0o600); err != nil {
		return "", "", err
	}

	pub := PublicValues{SeedFingerprint: Fingerprint(seed)}
	data, _ := json.MarshalIndent(pub, "", "  ")
	publicPath = filepath.Join(ArtifactDir, "public.json")
	if err = os.WriteFile(publicPath, append(data, '\n'), 0o644); err != nil {
		return "", "", err
	}
	return inputPath, publicPath, nil
}

// Toolchain reports the path to a Ziren prover CLI if one is installed.
func Toolchain() (string, bool) {
	for _, name := range []string{"cargo-prove", "ziren", "zkm"} {
		if p, err := exec.LookPath(name); err == nil {
			return p, true
		}
	}
	return "", false
}
