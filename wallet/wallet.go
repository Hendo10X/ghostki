// Package wallet handles standards-compliant HD key derivation.
//
// Unlike a naive seed[:32] slice, this derives keys along the canonical
// Ethereum path m/44'/60'/0'/0/index (BIP44). That means a mnemonic produced
// here imports cleanly into MetaMask, Rabby, Ledger, etc. and reproduces the
// exact same addresses — which is what makes deterministic, reproducible
// wallet sets possible.
package wallet

import (
	"crypto/ecdsa"
	"fmt"

	"github.com/ethereum/go-ethereum/crypto"
	hdwallet "github.com/miguelmota/go-ethereum-hdwallet"
	bip39 "github.com/tyler-smith/go-bip39"
)

// DefaultEntropyBits yields a 12-word mnemonic.
const DefaultEntropyBits = 128

// Account is a single derived key plus the metadata needed to reproduce it.
type Account struct {
	Address    string
	PrivateKey string // 0x-prefixed hex
	Path       string // e.g. m/44'/60'/0'/0/0
	Index      uint32

	key *ecdsa.PrivateKey
}

// Signer exposes the underlying ECDSA key for signing transactions.
func (a *Account) Signer() *ecdsa.PrivateKey { return a.key }

// NewMnemonic creates a fresh BIP39 mnemonic.
func NewMnemonic(bits int) (string, error) {
	entropy, err := bip39.NewEntropy(bits)
	if err != nil {
		return "", err
	}
	return bip39.NewMnemonic(entropy)
}

// derivationPath returns the canonical Ethereum path for the given index.
func derivationPath(index uint32) string {
	return fmt.Sprintf("m/44'/60'/0'/0/%d", index)
}

// Derive returns the account at the given index for a mnemonic. Deriving the
// same (mnemonic, index) pair always yields the same account — this is the
// property that lets a project seed produce a stable, labeled set of wallets.
func Derive(mnemonic string, index uint32) (*Account, error) {
	if !bip39.IsMnemonicValid(mnemonic) {
		return nil, fmt.Errorf("invalid mnemonic")
	}

	w, err := hdwallet.NewFromMnemonic(mnemonic)
	if err != nil {
		return nil, err
	}

	path, err := hdwallet.ParseDerivationPath(derivationPath(index))
	if err != nil {
		return nil, err
	}

	account, err := w.Derive(path, false)
	if err != nil {
		return nil, err
	}

	priv, err := w.PrivateKey(account)
	if err != nil {
		return nil, err
	}

	privHex, err := w.PrivateKeyHex(account)
	if err != nil {
		return nil, err
	}

	return &Account{
		Address:    account.Address.Hex(),
		PrivateKey: "0x" + privHex,
		Path:       derivationPath(index),
		Index:      index,
		key:        priv,
	}, nil
}

// FromPrivateKey rebuilds an Account from a stored hex private key (no path).
func FromPrivateKey(privHex string) (*Account, error) {
	key, err := crypto.HexToECDSA(strip0x(privHex))
	if err != nil {
		return nil, err
	}
	return &Account{
		Address:    crypto.PubkeyToAddress(key.PublicKey).Hex(),
		PrivateKey: "0x" + strip0x(privHex),
		key:        key,
	}, nil
}

func strip0x(s string) string {
	if len(s) >= 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		return s[2:]
	}
	return s
}
