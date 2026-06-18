// Package chain wraps the bits of go-ethereum needed to move test funds:
// check a balance, fund a burner from home, and sweep a burner dry back home.
package chain

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"

	"ghostki/wallet"
)

// gasLimitTransfer is the fixed cost of a plain value transfer.
const gasLimitTransfer = 21000

// Client is a thin RPC wrapper bound to one chain.
type Client struct {
	ec      *ethclient.Client
	chainID *big.Int
}

// Dial connects to an RPC endpoint and caches the chain ID.
func Dial(ctx context.Context, rpcURL string) (*Client, error) {
	if rpcURL == "" {
		return nil, fmt.Errorf("no RPC URL configured (set GHOSTKI_RPC_URL)")
	}
	ec, err := ethclient.DialContext(ctx, rpcURL)
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", rpcURL, err)
	}
	chainID, err := ec.ChainID(ctx)
	if err != nil {
		return nil, fmt.Errorf("fetch chain id: %w", err)
	}
	return &Client{ec: ec, chainID: chainID}, nil
}

// ChainID returns the connected chain's ID.
func (c *Client) ChainID() *big.Int { return c.chainID }

// Balance returns the wei balance of an address.
func (c *Client) Balance(ctx context.Context, addr string) (*big.Int, error) {
	return c.ec.BalanceAt(ctx, common.HexToAddress(addr), nil)
}

// Send transfers amount wei from a hex private key to an address and returns
// the transaction hash. It does not wait for the receipt.
func (c *Client) Send(ctx context.Context, fromKeyHex, toAddr string, amount *big.Int) (string, error) {
	acct, err := wallet.FromPrivateKey(fromKeyHex)
	if err != nil {
		return "", err
	}
	from := common.HexToAddress(acct.Address)

	nonce, err := c.ec.PendingNonceAt(ctx, from)
	if err != nil {
		return "", fmt.Errorf("nonce: %w", err)
	}
	gasPrice, err := c.ec.SuggestGasPrice(ctx)
	if err != nil {
		return "", fmt.Errorf("gas price: %w", err)
	}

	to := common.HexToAddress(toAddr)
	tx := types.NewTx(&types.LegacyTx{
		Nonce:    nonce,
		To:       &to,
		Value:    amount,
		Gas:      gasLimitTransfer,
		GasPrice: gasPrice,
	})

	signer := types.LatestSignerForChainID(c.chainID)
	signed, err := types.SignTx(tx, signer, acct.Signer())
	if err != nil {
		return "", fmt.Errorf("sign: %w", err)
	}
	if err := c.ec.SendTransaction(ctx, signed); err != nil {
		return "", fmt.Errorf("broadcast: %w", err)
	}
	return signed.Hash().Hex(), nil
}

// Sweep sends a burner's entire balance, minus gas, back to a destination.
// Returns the tx hash and the amount swept. If the balance can't cover gas it
// returns a zero amount and no error so callers can treat it as a no-op.
func (c *Client) Sweep(ctx context.Context, fromKeyHex, toAddr string) (string, *big.Int, error) {
	acct, err := wallet.FromPrivateKey(fromKeyHex)
	if err != nil {
		return "", nil, err
	}
	balance, err := c.Balance(ctx, acct.Address)
	if err != nil {
		return "", nil, err
	}
	gasPrice, err := c.ec.SuggestGasPrice(ctx)
	if err != nil {
		return "", nil, fmt.Errorf("gas price: %w", err)
	}

	gasCost := new(big.Int).Mul(gasPrice, big.NewInt(gasLimitTransfer))
	amount := new(big.Int).Sub(balance, gasCost)
	if amount.Sign() <= 0 {
		return "", big.NewInt(0), nil // dust, not worth a tx
	}

	hash, err := c.Send(ctx, fromKeyHex, toAddr, amount)
	if err != nil {
		return "", nil, err
	}
	return hash, amount, nil
}

// WaitMined blocks until a tx is mined or the context expires.
func (c *Client) WaitMined(ctx context.Context, hash string) error {
	h := common.HexToHash(hash)
	for {
		receipt, err := c.ec.TransactionReceipt(ctx, h)
		if err == nil && receipt != nil {
			if receipt.Status == types.ReceiptStatusSuccessful {
				return nil
			}
			return fmt.Errorf("tx %s reverted", hash)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// AddressFromKey is a small helper for callers that only have a key.
func AddressFromKey(privHex string) (string, error) {
	key, err := crypto.HexToECDSA(strip0x(privHex))
	if err != nil {
		return "", err
	}
	return crypto.PubkeyToAddress(key.PublicKey).Hex(), nil
}

func strip0x(s string) string {
	if len(s) >= 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		return s[2:]
	}
	return s
}
