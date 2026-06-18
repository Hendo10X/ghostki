package wallet

import "testing"

// The canonical Hardhat/Anvil test mnemonic and its first two derived
// addresses. If Derive matches these, our BIP44 path is correct and mnemonics
// import cleanly into standard wallets.
const testMnemonic = "test test test test test test test test test test test junk"

func TestDeriveMatchesStandardWallets(t *testing.T) {
	want := []string{
		"0xf39Fd6e51aad88F6F4ce6aB8827279cffFb92266",
		"0x70997970C51812dc3A010C7d01b50e0d17dc79C8",
	}
	for i, addr := range want {
		acct, err := Derive(testMnemonic, uint32(i))
		if err != nil {
			t.Fatalf("derive index %d: %v", i, err)
		}
		if acct.Address != addr {
			t.Errorf("index %d: got %s, want %s", i, acct.Address, addr)
		}
		if acct.Path == "" || acct.PrivateKey == "" {
			t.Errorf("index %d: missing path or key", i)
		}
	}
}

func TestRoundTripFromPrivateKey(t *testing.T) {
	acct, err := Derive(testMnemonic, 0)
	if err != nil {
		t.Fatal(err)
	}
	rebuilt, err := FromPrivateKey(acct.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	if rebuilt.Address != acct.Address {
		t.Errorf("round trip: got %s, want %s", rebuilt.Address, acct.Address)
	}
}
