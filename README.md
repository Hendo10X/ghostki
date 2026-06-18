# Ghostki Engine

**Ephemeral and deterministic wallets for testing — that clean up after themselves and that your whole team and CI can trust.**

Anyone can generate a keypair in one line. Ghostki's value isn't key generation — it's the **lifecycle and the guarantees around it**:

- 🔥 **Burners that self-clean** — spawn a throwaway wallet, fund it, use it, then sweep its funds home and destroy the key in one step. Ghostki remembers every burner it ever made so nothing leaks and no test ETH is lost.
- 🧬 **Deterministic sets** — one seed → the same named wallets (`alice`, `bob`, `deployer`) on every machine and every CI run. Reproducible fixtures, enforced in CI.
- 🛡️ **Zero-knowledge seed ownership** — prove you hold the project seed without revealing it, via the [Ziren](https://github.com/ProjectZKM/Ziren) zkVM (experimental).

All standards-compliant: keys derive along `m/44'/60'/0'/0/index` (BIP-44), so every mnemonic imports cleanly into MetaMask, Rabby, Ledger, Anvil, and Hardhat.

---

## Install

```bash
go build -o ghostki .      # or: go build -o ghostki.exe . on Windows
```

Run with no arguments for the interactive TUI, or with a subcommand for scripts/CI:

```bash
./ghostki                  # interactive menu
./ghostki sync --check     # non-interactive (CI)
```

---

## Mode 1 — Burner wallets

A throwaway wallet you never have to think about. Full lifecycle:

| Step | TUI | CLI | What it does |
|------|-----|-----|--------------|
| **Spawn** | Spawn a burner | — | Forge a correct wallet, track it, optionally inject into `.env` |
| **Fund** | Fund a burner | — | Send test ETH from your home wallet |
| **List** | List burners | — | Show every burner + live balances |
| **Sweep** | Sweep a burner | — | Return remaining funds to your home wallet |
| **Burn** | Burn a burner | — | Destroy the key and scrub it from `.env` (irreversible) |
| **Vanish** | Vanish a burner | `ghostki vanish <ref> --yes` | Sweep **then** burn, in one shot |

`vanish` sweeps *before* it burns and **only burns if the sweep succeeds** — so a destroyed key can never strand funds.

### Config (only needed for fund/sweep)

Add to `.env`:

```dotenv
GHOSTKI_RPC_URL=http://localhost:8545
GHOSTKI_HOME_PRIVATE_KEY=0x...      # funds burners and receives sweeps
```

Spawn, list, and burn work fully offline without these.

---

## Mode 2 — Deterministic wallet sets

The problem: everyone's local test wallets differ, so tests behave differently per machine and break in CI.

The fix: **one secret seed → the same named wallets everywhere, forever.**

1. Declare the accounts you want in `ghostki.json`:

   ```json
   { "accounts": [ { "label": "deployer" }, { "label": "alice" }, { "label": "bob" } ] }
   ```

   (`ghostki init` scaffolds this for you.)

2. Derive them:

   ```bash
   ghostki sync
   ```

   This writes two files:
   - **`ghostki.lock.json`** — public addresses only. **Commit this** so the whole team agrees on the set.
   - **`.env`** — the private keys. Secret, gitignored.

3. The seed comes from `$GHOSTKI_PROJECT_SEED` (a CI secret) or a local `.ghostki/seed` file that is auto-created and never committed.

### `sync` flags

```
--manifest PATH   accounts manifest      (default ghostki.json)
--lock PATH       expected addresses     (default ghostki.lock.json)
--env PATH        .env to inject into    (default .env)
--no-env          do not write private keys to .env
--check           verify only; exit non-zero on drift, write nothing
```

---

## CI — catch wallet drift automatically

`ghostki sync --check` re-derives the set and fails if it doesn't match the committed `ghostki.lock.json` — so an accidental seed or manifest change is caught **before** it reaches anyone.

A reusable GitHub Action is included ([`action.yml`](action.yml)):

```yaml
# .github/workflows/wallets.yml
name: Wallets
on: [pull_request, push]
jobs:
  verify-wallets:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: ./                            # or your-org/ghostki@v1
        with:
          seed: ${{ secrets.GHOSTKI_PROJECT_SEED }}
          check: 'true'
```

Add a repository secret named `GHOSTKI_PROJECT_SEED` (a BIP-39 mnemonic).

---

## Mode 3 — Zero-knowledge seed ownership (experimental)

Prove the statement **"I know the project seed behind fingerprint `F`"** without revealing the seed — using the [Ziren](https://github.com/ProjectZKM/Ziren) zkVM.

- The guest program ([`zkguest/`](zkguest/main.go)) runs *inside* the zkVM. It reads the seed as a **private** input, computes its fingerprint with the SHA-256 precompile, and commits only the **public** fingerprint (the same one in `ghostki.lock.json`).
- The host stages the job:

  ```bash
  ghostki prove
  ```

  This serializes the seed into the guest's exact input format, writes the expected public values to `.ghostki/zk/`, and sanity-checks the witness against your lockfile.

- The SNARK itself is produced by the external Ziren toolchain (not bundled):

  ```bash
  GOOS=linux GOARCH=mipsle GOMIPS=softfloat go build -o ghostki-guest ./zkguest
  # then run the Ziren prover on ghostki-guest with .ghostki/zk/input.bin
  ```

A valid proof convinces anyone that you hold the real seed behind a committed wallet set — useful for proving membership/authority without ever exposing the seed.

> The guest compiles and links for the MIPS target today. Proving/verifying requires installing [Ziren](https://github.com/ProjectZKM/Ziren).

---

## Security model

- **`.env`, `.ghostki/`, and `.claude/` are gitignored.** Private keys and the seed never enter git. Only public addresses (`ghostki.lock.json`) are meant to be committed.
- **Burner keys use independent entropy**, so `burn`/`vanish` are *truly* irreversible — the key cannot be re-derived.
- **The project seed** (deterministic mode) is shared via a secret, never written to a tracked file. Its fingerprint is a one-way hash — committing it reveals nothing.
- For real test networks, treat `GHOSTKI_HOME_PRIVATE_KEY` as a low-value, testnet-only key.

---

## Architecture

| Package | Responsibility |
|---------|----------------|
| [`wallet/`](wallet/wallet.go) | Standards-compliant BIP-44 HD derivation (with a test against the Anvil vector) |
| [`ledger/`](ledger/ledger.go) | On-disk source of truth for every burner's lifecycle |
| [`chain/`](chain/chain.go) | `Balance` / fund / sweep over go-ethereum |
| [`envfile/`](envfile/envfile.go) | Labeled inject + scrub of `.env` |
| [`fixtures/`](fixtures/fixtures.go) | Deterministic sets, lockfile, drift detection |
| [`config/`](config/config.go) | Loads RPC + home key from `.env` |
| [`zk/`](zk/zk.go) + [`zkguest/`](zkguest/main.go) | Host staging + zkVM guest for seed-ownership proofs |
| [`main.go`](main.go) / [`cli.go`](cli.go) | Interactive TUI / non-interactive CLI |

Build everything: `go build ./...` &nbsp;·&nbsp; test: `go test ./...`

> Use `go run .` (the package), not `go run main.go` — the code spans multiple files.

---

## Command reference

```
ghostki                      Interactive TUI
ghostki init                 Create a starter ghostki.json
ghostki sync                 Derive the deterministic set
ghostki sync --check         Verify against ghostki.lock.json (CI)
ghostki vanish <ref> --yes   Sweep a burner home, then destroy it
ghostki prove                Stage a zkVM proof of seed ownership
ghostki version              Print version
ghostki help                 Show usage
```
