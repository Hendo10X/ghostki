package main

import (
	"crypto/ecdsa"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"

	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/lipgloss"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/tyler-smith/go-bip39"
)

// WalletResponse defines the JSON structure sent to React
type WalletResponse struct {
	Mnemonic   string `json:"mnemonic"`
	PrivateKey string `json:"privateKey"`
	Address    string `json:"address"`
}

func generateWallet() (string, string, string, error) {
	entropy, err := bip39.NewEntropy(128)
	if err != nil {
		return "", "", "", err
	}

	mnemonic, err := bip39.NewMnemonic(entropy)
	if err != nil {
		return "", "", "", err
	}

	seed := bip39.NewSeed(mnemonic, "")

	privateKey, err := crypto.ToECDSA(seed[:32])
	if err != nil {
		return "", "", "", err
	}

	publicKey := privateKey.Public()
	publicKeyECDSA, ok := publicKey.(*ecdsa.PublicKey)
	if !ok {
		return "", "", "", fmt.Errorf("failed to cast public key")
	}

	address := crypto.PubkeyToAddress(*publicKeyECDSA).Hex()
	privateKeyBytes := crypto.FromECDSA(privateKey)
	privateKeyHex := hexutil.Encode(privateKeyBytes)

	return mnemonic, privateKeyHex, address, nil
}

func injectIntoEnv(privateKey string, address string) error {
	filename := ".env"

	file, err := os.OpenFile(filename, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer file.Close()

	envData := fmt.Sprintf("\n# Generated via Ghostki\nTEST_WALLET_ADDRESS=%s\nTEST_WALLET_PRIVATE_KEY=%s\n", address, privateKey)

	if _, err := file.WriteString(envData); err != nil {
		return err
	}

	return nil
}

// handleGenerateWallet serves the frontend request
func handleGenerateWallet(w http.ResponseWriter, r *http.Request) {
	// CORS headers to allow React to communicate with Go locally
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	mnemonic, privKey, address, err := generateWallet()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	resp := WalletResponse{
		Mnemonic:   mnemonic,
		PrivateKey: privKey,
		Address:    address,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func main() {
	var action string

	form := huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().
				Title("Ghostki Engine").
				Options(
					huh.NewOption("Generate & Inject into .env", "inject"),
					huh.NewOption("Generate & Print Only", "print"),
					huh.NewOption("Start Web Server (React API)", "server"),
				).
				Value(&action),
		),
	)

	err := form.Run()
	if err != nil {
		log.Fatal(err)
	}

	// Route 1: Server Mode
	if action == "server" {
		http.HandleFunc("/api/wallet", handleGenerateWallet)
		fmt.Println("Ghostki API running on http://localhost:8080")
		fmt.Println("Waiting for requests from React...")
		log.Fatal(http.ListenAndServe(":8080", nil))
	}

	// Route 2: Standard CLI Mode
	mnemonic, privKey, address, err := generateWallet()
	if err != nil {
		log.Fatalf("Critical Error: %v", err)
	}

	if action == "inject" {
		err = injectIntoEnv(privKey, address)
		if err != nil {
			log.Fatalf("Failed to write to .env: %v", err)
		}
	}

	boxStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("63")).
		Padding(1, 2).
		Margin(1, 0)

	walletDetails := fmt.Sprintf("Success! Wallet Forged\n\nAddress:     %s\nPrivate Key: %s\nMnemonic:    %s", address, privKey, mnemonic)

	fmt.Println(boxStyle.Render(walletDetails))

	if action == "inject" {
		successText := lipgloss.NewStyle().Foreground(lipgloss.Color("42")).Render("Credentials successfully injected into local .env file")
		fmt.Println(successText)
	}
}