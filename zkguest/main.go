//go:build mipsle

// Command zkguest is the Ghostki zero-knowledge guest program. It runs *inside*
// the Ziren zkVM (MIPS target), so it only builds with the mipsle constraint.
//
// What it proves:
//
//	"I know the project seed S whose fingerprint is F"
//
// The seed is read as a PRIVATE input and never committed. Only the first 8
// bytes of SHA-256(S) — the same fingerprint stored in ghostki.lock.json — are
// committed as the PUBLIC output. A valid proof therefore convinces a verifier
// that the prover holds the real seed behind a committed deterministic wallet
// set, without revealing the seed itself.
//
// The SHA-256 here uses the zkVM precompile (zk.Sha256), so the constraint
// count stays small.
package main

import zk "github.com/ProjectZKM/Ziren/crates/go-runtime/zkvm_runtime"

func main() {
	// PRIVATE: the project seed (mnemonic) bytes.
	seed := zk.Read[[]byte]()

	// In-circuit fingerprint via the SHA-256 precompile.
	digest := zk.Sha256(seed)
	var fingerprint [8]byte
	copy(fingerprint[:], digest[:8])

	// PUBLIC: the fingerprint only. Reveals nothing about the seed.
	zk.Commit(fingerprint)
}
