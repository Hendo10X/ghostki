package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"os"
	"time"

	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/lipgloss"

	"ghostki/chain"
	"ghostki/config"
	"ghostki/envfile"
	"ghostki/ledger"
	"ghostki/wallet"
)

const envPath = ".env"

var (
	titleStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("63"))
	boxStyle     = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("63")).Padding(1, 2).Margin(1, 0)
	successStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("42"))
	warnStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
	dimStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
)

func main() {
	// Any args -> non-interactive CLI (scripts/CI). No args -> interactive TUI.
	if len(os.Args) > 1 {
		runCLI(os.Args[1:])
		return
	}

	cfg, err := config.Load(envPath)
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	led, err := ledger.Load(ledger.DefaultPath())
	if err != nil {
		log.Fatalf("ledger: %v", err)
	}

	var action string
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().
				Title("Ghostki Engine — ephemeral wallet lifecycle").
				Options(
					huh.NewOption("Spawn a burner", "spawn"),
					huh.NewOption("List burners", "list"),
					huh.NewOption("Fund a burner (from home)", "fund"),
					huh.NewOption("Sweep a burner (funds home)", "sweep"),
					huh.NewOption("Burn a burner (destroy + scrub)", "burn"),
					huh.NewOption("Vanish a burner (sweep + burn)", "vanish"),
					huh.NewOption("Sync deterministic set (project seed)", "sync"),
					huh.NewOption("Prove seed ownership (zkVM)", "prove"),
					huh.NewOption("Start web server (React API)", "server"),
				).
				Value(&action),
		),
	)
	if err := form.Run(); err != nil {
		log.Fatal(err)
	}

	switch action {
	case "spawn":
		err = cmdSpawn(led)
	case "list":
		err = cmdList(cfg, led)
	case "fund":
		err = cmdFund(cfg, led)
	case "sweep":
		err = cmdSweep(cfg, led)
	case "burn":
		err = cmdBurn(cfg, led)
	case "vanish":
		err = cmdVanish(cfg, led)
	case "sync":
		err = cmdSyncTUI()
	case "prove":
		err = cmdProve(nil)
	case "server":
		runServer(led)
		return
	}
	if err != nil {
		fmt.Println(warnStyle.Render("Error: " + err.Error()))
		os.Exit(1)
	}
}

// cmdSpawn forges a new burner with correct BIP44 derivation and tracks it.
func cmdSpawn(led *ledger.Ledger) error {
	defaultLabel := fmt.Sprintf("burner-%d", len(led.Entries))
	label := defaultLabel
	inject := true

	form := huh.NewForm(huh.NewGroup(
		huh.NewInput().Title("Label").Value(&label).Placeholder(defaultLabel),
		huh.NewConfirm().Title("Inject into .env?").Value(&inject),
	))
	if err := form.Run(); err != nil {
		return err
	}
	if label == "" {
		label = defaultLabel
	}
	if led.Get(label) != nil {
		return fmt.Errorf("label %q already in use", label)
	}

	mnemonic, err := wallet.NewMnemonic(wallet.DefaultEntropyBits)
	if err != nil {
		return err
	}
	acct, err := wallet.Derive(mnemonic, 0)
	if err != nil {
		return err
	}

	entry := &ledger.Entry{
		Label:      label,
		Address:    acct.Address,
		Path:       acct.Path,
		Index:      acct.Index,
		PrivateKey: acct.PrivateKey,
		Mnemonic:   mnemonic,
		Status:     ledger.StatusActive,
		CreatedAt:  time.Now(),
	}
	if inject {
		if err := envfile.Inject(envPath, label, acct.Address, acct.PrivateKey); err != nil {
			return err
		}
		entry.Injected = true
	}
	if err := led.Add(entry); err != nil {
		return err
	}

	details := fmt.Sprintf("Burner spawned: %s\n\nAddress:     %s\nPrivate Key: %s\nMnemonic:    %s\nPath:        %s",
		titleStyle.Render(label), acct.Address, acct.PrivateKey, mnemonic, acct.Path)
	fmt.Println(boxStyle.Render(details))
	if inject {
		fmt.Println(successStyle.Render("Injected into .env as " + envfile.VarName(label, "PRIVATE_KEY")))
	}
	return nil
}

// cmdList prints every tracked burner, with live balances when a chain is set.
func cmdList(cfg *config.Config, led *ledger.Ledger) error {
	if len(led.Entries) == 0 {
		fmt.Println(dimStyle.Render("No burners yet. Spawn one."))
		return nil
	}

	var cl *chain.Client
	if cfg.HasChain() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		c, err := chain.Dial(ctx, cfg.RPCURL)
		if err != nil {
			fmt.Println(warnStyle.Render("(chain unavailable: " + err.Error() + ")"))
		} else {
			cl = c
		}
	}

	var rows string
	for _, e := range led.Entries {
		bal := ""
		if cl != nil && e.Status != ledger.StatusBurned {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			if wei, err := cl.Balance(ctx, e.Address); err == nil {
				bal = "  " + formatEth(wei) + " ETH"
			}
			cancel()
		}
		status := string(e.Status)
		switch e.Status {
		case ledger.StatusActive:
			status = successStyle.Render(status)
		case ledger.StatusSwept:
			status = warnStyle.Render(status)
		case ledger.StatusBurned:
			status = dimStyle.Render(status)
		}
		rows += fmt.Sprintf("%-14s %s  [%s]%s\n", e.Label, e.Address, status, bal)
	}
	fmt.Println(boxStyle.Render("Tracked burners\n\n" + rows))
	return nil
}

// cmdFund sends ETH from the home wallet to a chosen burner.
func cmdFund(cfg *config.Config, led *ledger.Ledger) error {
	if !cfg.HasChain() || !cfg.HasHome() {
		return fmt.Errorf("funding needs GHOSTKI_RPC_URL and GHOSTKI_HOME_PRIVATE_KEY in .env")
	}
	target := led.Get(pick(led, "Fund which burner?"))
	if target == nil {
		return fmt.Errorf("no burner selected")
	}

	amountEth := "0.01"
	if err := huh.NewForm(huh.NewGroup(
		huh.NewInput().Title("Amount (ETH)").Value(&amountEth),
	)).Run(); err != nil {
		return err
	}
	amount, ok := ethToWei(amountEth)
	if !ok {
		return fmt.Errorf("invalid amount %q", amountEth)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cl, err := chain.Dial(ctx, cfg.RPCURL)
	if err != nil {
		return err
	}
	hash, err := cl.Send(ctx, cfg.HomePrivateKey, target.Address, amount)
	if err != nil {
		return err
	}

	target.FundedWei = addWei(target.FundedWei, amount)
	target.TxHistory = append(target.TxHistory, hash)
	if err := led.Save(); err != nil {
		return err
	}
	fmt.Println(successStyle.Render(fmt.Sprintf("Sent %s ETH to %s\ntx: %s", amountEth, target.Label, hash)))
	return nil
}

// sweepBurner returns a burner's balance (minus gas) to the home wallet and
// records it. The returned amount is zero if there was only dust to move.
func sweepBurner(cfg *config.Config, led *ledger.Ledger, target *ledger.Entry) (*big.Int, string, error) {
	if !cfg.HasChain() || !cfg.HasHome() {
		return nil, "", fmt.Errorf("sweeping needs GHOSTKI_RPC_URL and GHOSTKI_HOME_PRIVATE_KEY in .env")
	}
	if target.Status == ledger.StatusBurned {
		return nil, "", fmt.Errorf("%s is burned — key is gone, cannot sweep", target.Label)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cl, err := chain.Dial(ctx, cfg.RPCURL)
	if err != nil {
		return nil, "", err
	}
	hash, amount, err := cl.Sweep(ctx, target.PrivateKey, cfg.HomeAddress)
	if err != nil {
		return nil, "", err
	}
	if amount.Sign() == 0 {
		return amount, "", nil
	}

	target.Status = ledger.StatusSwept
	target.SweptWei = addWei(target.SweptWei, amount)
	target.TxHistory = append(target.TxHistory, hash)
	if err := led.Save(); err != nil {
		return nil, "", err
	}
	return amount, hash, nil
}

// burnBurner destroys a burner's key and scrubs it from .env. Irreversible.
func burnBurner(led *ledger.Ledger, target *ledger.Entry) error {
	if target.Status == ledger.StatusBurned {
		return fmt.Errorf("%s is already burned", target.Label)
	}
	if target.Injected {
		if err := envfile.Scrub(envPath, target.Label, target.PrivateKey); err != nil {
			return err
		}
	}
	target.PrivateKey = ""
	target.Mnemonic = ""
	target.Status = ledger.StatusBurned
	target.Injected = false
	return led.Save()
}

// cmdSweep returns a burner's remaining balance to the home wallet.
func cmdSweep(cfg *config.Config, led *ledger.Ledger) error {
	target := led.Get(pick(led, "Sweep which burner?"))
	if target == nil {
		return fmt.Errorf("no burner selected")
	}
	amount, hash, err := sweepBurner(cfg, led, target)
	if err != nil {
		return err
	}
	if amount.Sign() == 0 {
		fmt.Println(dimStyle.Render(target.Label + " has only dust — nothing worth sweeping."))
		return nil
	}
	fmt.Println(successStyle.Render(fmt.Sprintf("Swept %s ETH home from %s\ntx: %s", formatEth(amount), target.Label, hash)))
	return nil
}

// cmdBurn destroys a burner's key and scrubs it from .env. Irreversible.
func cmdBurn(_ *config.Config, led *ledger.Ledger) error {
	target := led.Get(pick(led, "Burn which burner?"))
	if target == nil {
		return fmt.Errorf("no burner selected")
	}
	if target.Status == ledger.StatusBurned {
		return fmt.Errorf("%s is already burned", target.Label)
	}

	confirm := false
	msg := fmt.Sprintf("Permanently destroy the key for %s (%s)?", target.Label, target.Address)
	if target.Status == ledger.StatusActive {
		msg += "\nIt hasn't been swept — any funds left on it will be lost forever."
	}
	if err := huh.NewForm(huh.NewGroup(
		huh.NewConfirm().Title(msg).Value(&confirm),
	)).Run(); err != nil {
		return err
	}
	if !confirm {
		fmt.Println(dimStyle.Render("Aborted."))
		return nil
	}

	if err := burnBurner(led, target); err != nil {
		return err
	}
	fmt.Println(successStyle.Render("Burned " + target.Label + " — key destroyed and scrubbed from .env."))
	return nil
}

// vanish sweeps a burner home, then burns it. Crucially, if the sweep fails it
// does NOT burn — losing the key would strand the funds. With chain config
// absent it skips straight to burning (an empty/unused burner).
func vanish(cfg *config.Config, led *ledger.Ledger, target *ledger.Entry) error {
	if target.Status == ledger.StatusBurned {
		return fmt.Errorf("%s is already burned", target.Label)
	}

	if cfg.HasChain() && cfg.HasHome() {
		amount, hash, err := sweepBurner(cfg, led, target)
		if err != nil {
			return fmt.Errorf("sweep failed — key NOT burned, funds are safe: %w", err)
		}
		if amount.Sign() > 0 {
			fmt.Println(successStyle.Render(fmt.Sprintf("Swept %s ETH home (tx %s)", formatEth(amount), hash)))
		} else {
			fmt.Println(dimStyle.Render("Nothing worth sweeping."))
		}
	} else {
		fmt.Println(warnStyle.Render("No chain configured — skipping sweep, burning directly."))
	}

	if err := burnBurner(led, target); err != nil {
		return err
	}
	fmt.Println(successStyle.Render("Vanished " + target.Label + " — swept home and key destroyed."))
	return nil
}

// cmdVanish is the interactive sweep-then-burn.
func cmdVanish(cfg *config.Config, led *ledger.Ledger) error {
	target := led.Get(pick(led, "Vanish which burner? (sweep + burn)"))
	if target == nil {
		return fmt.Errorf("no burner selected")
	}
	if target.Status == ledger.StatusBurned {
		return fmt.Errorf("%s is already burned", target.Label)
	}

	confirm := false
	msg := fmt.Sprintf("Sweep %s (%s) home, then permanently destroy its key?", target.Label, target.Address)
	if err := huh.NewForm(huh.NewGroup(
		huh.NewConfirm().Title(msg).Value(&confirm),
	)).Run(); err != nil {
		return err
	}
	if !confirm {
		fmt.Println(dimStyle.Render("Aborted."))
		return nil
	}
	return vanish(cfg, led, target)
}

// pick presents a select of non-burned burners and returns the chosen address.
func pick(led *ledger.Ledger, title string) string {
	active := led.Active()
	if len(active) == 0 {
		return ""
	}
	opts := make([]huh.Option[string], 0, len(active))
	for _, e := range active {
		opts = append(opts, huh.NewOption(fmt.Sprintf("%s  (%s) [%s]", e.Label, e.Address, e.Status), e.Address))
	}
	var choice string
	huh.NewForm(huh.NewGroup(
		huh.NewSelect[string]().Title(title).Options(opts...).Value(&choice),
	)).Run()
	return choice
}

// --- server mode (React API) -------------------------------------------------

// WalletResponse is the JSON returned to the frontend.
type WalletResponse struct {
	Label      string `json:"label"`
	Mnemonic   string `json:"mnemonic"`
	PrivateKey string `json:"privateKey"`
	Address    string `json:"address"`
	Path       string `json:"path"`
}

func runServer(led *ledger.Ledger) {
	http.HandleFunc("/api/wallet", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}

		mnemonic, err := wallet.NewMnemonic(wallet.DefaultEntropyBits)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		acct, err := wallet.Derive(mnemonic, 0)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		label := fmt.Sprintf("burner-%d", len(led.Entries))
		_ = led.Add(&ledger.Entry{
			Label: label, Address: acct.Address, Path: acct.Path, Index: acct.Index,
			PrivateKey: acct.PrivateKey, Mnemonic: mnemonic,
			Status: ledger.StatusActive, CreatedAt: time.Now(),
		})

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(WalletResponse{
			Label: label, Mnemonic: mnemonic, PrivateKey: acct.PrivateKey,
			Address: acct.Address, Path: acct.Path,
		})
	})

	fmt.Println(titleStyle.Render("Ghostki API on http://localhost:8080"))
	fmt.Println(dimStyle.Render("Burners served here are tracked in the ledger."))
	log.Fatal(http.ListenAndServe(":8080", nil))
}

// --- wei/eth helpers ---------------------------------------------------------

var weiPerEth = new(big.Float).SetFloat64(1e18)

func formatEth(wei *big.Int) string {
	f := new(big.Float).Quo(new(big.Float).SetInt(wei), weiPerEth)
	return f.Text('f', 6)
}

func ethToWei(eth string) (*big.Int, bool) {
	f, ok := new(big.Float).SetString(eth)
	if !ok {
		return nil, false
	}
	wei, _ := new(big.Float).Mul(f, weiPerEth).Int(nil)
	if wei.Sign() < 0 {
		return nil, false
	}
	return wei, true
}

func addWei(existing string, delta *big.Int) string {
	sum := new(big.Int).Set(delta)
	if existing != "" {
		if prev, ok := new(big.Int).SetString(existing, 10); ok {
			sum.Add(sum, prev)
		}
	}
	return sum.String()
}
