package main

import (
	"flag"
	"fmt"
	"os"

	"ghostki/config"
	"ghostki/envfile"
	"ghostki/fixtures"
	"ghostki/ledger"
	"ghostki/zk"
)

const version = "0.2.0"

// runCLI handles non-interactive subcommands (for scripts and CI). When no
// args are given, main() falls back to the interactive TUI instead.
func runCLI(args []string) {
	switch args[0] {
	case "sync":
		mustCLI(cmdSync(args[1:]))
	case "init":
		mustCLI(cmdInit(args[1:]))
	case "vanish":
		mustCLI(cmdVanishCLI(args[1:]))
	case "prove":
		mustCLI(cmdProve(args[1:]))
	case "version", "--version", "-v":
		fmt.Println("ghostki " + version)
	case "help", "--help", "-h":
		printUsage()
	default:
		fmt.Fprintln(os.Stderr, "unknown command: "+args[0])
		printUsage()
		os.Exit(1)
	}
}

func mustCLI(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "ghostki: "+err.Error())
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Print(`ghostki — ephemeral & deterministic wallets for testing

Usage:
  ghostki              Launch the interactive TUI (spawn/fund/sweep/burn)
  ghostki init         Create a starter ghostki.json manifest
  ghostki sync         Derive the deterministic account set from the project seed
  ghostki sync --check Verify derived addresses match ghostki.lock.json (CI)
  ghostki vanish REF --yes   Sweep a burner home, then destroy it (REF = label or address)
  ghostki prove        Prepare a zkVM proof that you hold the project seed (no seed revealed)
  ghostki version      Print version

sync flags:
  --manifest PATH   manifest file (default ghostki.json)
  --lock PATH       lockfile of expected addresses (default ghostki.lock.json)
  --env PATH        .env file to inject private keys into (default .env)
  --no-env          do not write private keys to .env
  --check           verify only; exit non-zero on drift, write nothing

The seed is read from $GHOSTKI_PROJECT_SEED (use a CI secret), or a local
.ghostki/seed file that is created automatically and never committed.
`)
}

// cmdVanishCLI runs a non-interactive sweep-then-burn. Because it's
// irreversible it refuses to act without --yes. Flag order is free:
// `ghostki vanish alice --yes` and `ghostki vanish --yes alice` both work.
func cmdVanishCLI(args []string) error {
	yes := false
	ref := ""
	for _, a := range args {
		switch a {
		case "--yes", "-y":
			yes = true
		default:
			if ref != "" {
				return fmt.Errorf("unexpected argument %q", a)
			}
			ref = a
		}
	}
	if ref == "" {
		return fmt.Errorf("usage: ghostki vanish <label-or-address> --yes")
	}

	cfg, err := config.Load(envPath)
	if err != nil {
		return err
	}
	led, err := ledger.Load(ledger.DefaultPath())
	if err != nil {
		return err
	}
	target := led.Get(ref)
	if target == nil {
		return fmt.Errorf("no burner %q in the ledger", ref)
	}
	if !yes {
		return fmt.Errorf("refusing without --yes: this sweeps %s (%s) home, then destroys its key", target.Label, target.Address)
	}
	return vanish(cfg, led, target)
}

// cmdProve stages a zero-knowledge proof of seed ownership: it derives the
// public fingerprint, serializes the seed as the guest's private input, and
// sanity-checks the witness against the committed lockfile. The SNARK itself is
// produced by the external Ziren toolchain — this prepares everything for it.
func cmdProve(args []string) error {
	fs := flag.NewFlagSet("prove", flag.ContinueOnError)
	lockPath := fs.String("lock", fixtures.DefaultLock, "lockfile to check the fingerprint against")
	if err := fs.Parse(args); err != nil {
		return err
	}

	seed, source, err := fixtures.ResolveSeed()
	if err != nil {
		return err
	}
	inputPath, publicPath, err := zk.PrepareInput(seed)
	if err != nil {
		return err
	}
	fp := zk.Fingerprint(seed)

	fmt.Println("Statement: \"I know the project seed behind fingerprint " + fp + "\"")
	fmt.Println("Seed source: " + source)

	// Native witness check: does this seed actually match the committed set?
	if lock, lerr := fixtures.LoadLock(*lockPath); lerr == nil {
		if lock.SeedFingerprint == fp {
			fmt.Println(successStyle.Render("OK: witness valid — seed matches " + *lockPath))
		} else {
			return fmt.Errorf("seed does not match %s (lock %s, seed %s)", *lockPath, lock.SeedFingerprint, fp)
		}
	}

	fmt.Println("\nProving job prepared:")
	fmt.Println("  guest program : ./zkguest         (committed; proves seed knowledge)")
	fmt.Println("  private input : " + inputPath + "  (the seed — secret, gitignored)")
	fmt.Println("  public values : " + publicPath)

	if path, ok := zk.Toolchain(); ok {
		fmt.Println(successStyle.Render("\nZiren toolchain detected: " + path))
	} else {
		fmt.Println(dimStyle.Render("\nZiren toolchain not found — install it to produce the proof:"))
		fmt.Println(dimStyle.Render("  https://github.com/ProjectZKM/Ziren"))
	}
	fmt.Println("Build the guest, then run the prover with the prepared input:")
	fmt.Println("  GOOS=linux GOARCH=mipsle GOMIPS=softfloat go build -o ghostki-guest ./zkguest")
	fmt.Println("  # feed " + inputPath + " to the guest as its hint input, then verify the")
	fmt.Println("  # committed public value equals " + fp)
	return nil
}

// cmdInit scaffolds a starter manifest.
func cmdInit(_ []string) error {
	if err := fixtures.WriteSampleManifest(fixtures.DefaultManifest); err != nil {
		return err
	}
	fmt.Println("Created " + fixtures.DefaultManifest + " — edit the account labels, then run `ghostki sync`.")
	return nil
}

// syncResult reports what a sync produced, for printing.
type syncResult struct {
	resolved []fixtures.Resolved
	source   string
	lock     *fixtures.Lock
}

// runSync is the shared core used by both the CLI and the TUI.
func runSync(manifestPath string) (*syncResult, error) {
	m, err := fixtures.LoadManifest(manifestPath)
	if err != nil {
		return nil, err
	}
	mnemonic, source, err := fixtures.ResolveSeed()
	if err != nil {
		return nil, err
	}
	resolved, err := fixtures.Derive(m, mnemonic)
	if err != nil {
		return nil, err
	}
	lock := &fixtures.Lock{
		SeedFingerprint: fixtures.Fingerprint(mnemonic),
		Accounts:        resolved,
	}
	return &syncResult{resolved: resolved, source: source, lock: lock}, nil
}

// cmdSyncTUI runs a default sync from the interactive menu, scaffolding a
// manifest first if the project doesn't have one yet.
func cmdSyncTUI() error {
	if _, err := os.Stat(fixtures.DefaultManifest); os.IsNotExist(err) {
		if err := fixtures.WriteSampleManifest(fixtures.DefaultManifest); err != nil {
			return err
		}
		fmt.Println(dimStyle.Render("Created starter " + fixtures.DefaultManifest))
	}

	res, err := runSync(fixtures.DefaultManifest)
	if err != nil {
		return err
	}
	if err := res.lock.Write(fixtures.DefaultLock); err != nil {
		return err
	}
	for _, a := range res.resolved {
		if err := envfile.Scrub(envPath, a.Label, ""); err != nil {
			return err
		}
		if err := envfile.Inject(envPath, a.Label, a.Address, a.PrivateKey); err != nil {
			return err
		}
	}

	var rows string
	for _, a := range res.resolved {
		rows += fmt.Sprintf("%-14s %s\n", a.Label, a.Address)
	}
	fmt.Println(boxStyle.Render(fmt.Sprintf("Deterministic set  (seed %s, %s)\n\n%s", res.lock.SeedFingerprint, res.source, rows)))
	fmt.Println(successStyle.Render("Wrote " + fixtures.DefaultLock + " (commit it) and injected keys into " + envPath))
	return nil
}

func cmdSync(args []string) error {
	fs := flag.NewFlagSet("sync", flag.ContinueOnError)
	manifestPath := fs.String("manifest", fixtures.DefaultManifest, "manifest file")
	lockPath := fs.String("lock", fixtures.DefaultLock, "lockfile of expected addresses")
	envOut := fs.String("env", envPath, "env file to inject private keys into")
	noEnv := fs.Bool("no-env", false, "do not write private keys to .env")
	check := fs.Bool("check", false, "verify against the lockfile, write nothing")
	if err := fs.Parse(args); err != nil {
		return err
	}

	res, err := runSync(*manifestPath)
	if err != nil {
		return err
	}

	// --check: compare to the committed lockfile and report drift. Writes nothing.
	if *check {
		existing, err := fixtures.LoadLock(*lockPath)
		if err != nil {
			return fmt.Errorf("no lockfile at %s — run `ghostki sync` locally (with the same seed as your CI secret) and commit %s, then --check can verify against it", *lockPath, *lockPath)
		}
		if err := existing.Verify(res.lock); err != nil {
			return err
		}
		fmt.Printf("OK: %d accounts match %s (seed %s, from %s)\n",
			len(res.resolved), *lockPath, res.lock.SeedFingerprint, res.source)
		return nil
	}

	// Write the committable lockfile (public addresses only).
	if err := res.lock.Write(*lockPath); err != nil {
		return err
	}
	// Inject private keys into .env, idempotently (scrub then re-add).
	if !*noEnv {
		for _, a := range res.resolved {
			if err := envfile.Scrub(*envOut, a.Label, ""); err != nil {
				return err
			}
			if err := envfile.Inject(*envOut, a.Label, a.Address, a.PrivateKey); err != nil {
				return err
			}
		}
	}

	fmt.Printf("Synced %d accounts from seed %s (%s):\n", len(res.resolved), res.lock.SeedFingerprint, res.source)
	for _, a := range res.resolved {
		fmt.Printf("  %-14s %s\n", a.Label, a.Address)
	}
	fmt.Println("Wrote " + *lockPath + " (commit it).")
	if !*noEnv {
		fmt.Println("Injected private keys into " + *envOut + " (gitignored).")
	}
	return nil
}
