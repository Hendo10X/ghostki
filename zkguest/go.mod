// Separate module: the zkVM guest compiles for the MIPS target with the Ziren
// toolchain, not as part of the host `go build ./...`.
module ghostki-zkguest

go 1.24.0

require github.com/ProjectZKM/Ziren/crates/go-runtime/zkvm_runtime v0.0.0-20260607022201-88e0521b82d3
