// Package config loads Ghostki's runtime settings from the environment, with a
// minimal .env loader so a project's existing .env "just works".
package config

import (
	"bufio"
	"os"
	"strings"

	"ghostki/chain"
)

// Config holds everything the chain operations need.
type Config struct {
	RPCURL         string // GHOSTKI_RPC_URL
	HomePrivateKey string // GHOSTKI_HOME_PRIVATE_KEY — funds burners, receives sweeps
	HomeAddress    string // derived from HomePrivateKey
	EnvPath        string // .env to inject into / scrub
}

// Load reads .env (if present) into the process environment, then builds a
// Config from environment variables.
func Load(envPath string) (*Config, error) {
	loadDotEnv(envPath)

	cfg := &Config{
		RPCURL:         os.Getenv("GHOSTKI_RPC_URL"),
		HomePrivateKey: os.Getenv("GHOSTKI_HOME_PRIVATE_KEY"),
		EnvPath:        envPath,
	}
	if cfg.HomePrivateKey != "" {
		addr, err := chain.AddressFromKey(cfg.HomePrivateKey)
		if err != nil {
			return nil, err
		}
		cfg.HomeAddress = addr
	}
	return cfg, nil
}

// HasChain reports whether on-chain operations (fund/sweep) are configured.
func (c *Config) HasChain() bool { return c.RPCURL != "" }

// HasHome reports whether a home wallet is set for funding and sweeping.
func (c *Config) HasHome() bool { return c.HomePrivateKey != "" }

// loadDotEnv loads KEY=VALUE lines into the environment without overwriting
// values already set in the real environment.
func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.Trim(strings.TrimSpace(val), `"'`)
		if _, exists := os.LookupEnv(key); !exists {
			os.Setenv(key, val)
		}
	}
}
