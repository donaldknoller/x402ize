package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/donaldknoller/x402ize/internal/cliutils"
	"github.com/ethereum/go-ethereum/accounts/keystore"
)

func main() {
	var (
		keystoreDir  = flag.String("keystore", "./keystore", "Directory where the keystore file will be written")
		password     = flag.String("password", "", "Keystore password (discouraged; prefer --password-file)")
		passwordFile = flag.String("password-file", "", "Path to a file containing the keystore password")
		allowEmpty   = flag.Bool("allow-empty-password", false, "Allow an empty password (INSECURE)")
		lightScrypt  = flag.Bool("light", false, "Use light scrypt parameters (faster but weaker encryption)")
	)

	flag.Parse()

	if *keystoreDir == "" {
		log.Fatal("keystore directory must be specified")
	}

	passphrase, err := cliutils.ResolvePassword(*password, *passwordFile, *allowEmpty)
	if err != nil {
		log.Fatalf("failed to resolve password: %v", err)
	}

	if err := os.MkdirAll(*keystoreDir, 0o700); err != nil {
		log.Fatalf("failed to create keystore directory: %v", err)
	}

	n, p := keystore.StandardScryptN, keystore.StandardScryptP
	if *lightScrypt {
		n, p = keystore.LightScryptN, keystore.LightScryptP
	}

	ks := keystore.NewKeyStore(*keystoreDir, n, p)
	account, err := ks.NewAccount(passphrase)
	if err != nil {
		log.Fatalf("failed to create account: %v", err)
	}

	filename := filepath.Base(account.URL.Path)
	keystorePath := filepath.Join(*keystoreDir, filename)

	fmt.Printf("Created x402 signing account\n")
	fmt.Printf("Address: %s\n", account.Address.Hex())
	fmt.Printf("Keystore file: %s\n", keystorePath)
	fmt.Printf("Password source: %s\n", describePasswordSource(*password, *passwordFile, *allowEmpty))
	fmt.Printf("Next: run the client with --keystore %s and the same password to generate X-PAYMENT headers.\n", *keystoreDir)
}

func describePasswordSource(password, passwordFile string, allowEmpty bool) string {
	switch {
	case passwordFile != "":
		return fmt.Sprintf("file (%s)", passwordFile)
	case password != "":
		return "inline flag"
	case allowEmpty:
		return "EMPTY PASSWORD (insecure)"
	default:
		return "environment variable (KEYSTORE_PASSWORD)"
	}
}
