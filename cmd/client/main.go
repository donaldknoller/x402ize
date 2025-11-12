package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/donaldknoller/x402ize/internal/cliutils"
	"github.com/donaldknoller/x402ize/pkg/client"
	"github.com/donaldknoller/x402ize/pkg/types"
)

var httpClient = &http.Client{
	Timeout: 15 * time.Second,
}

func main() {
	var (
		resourceURL      = flag.String("url", "http://localhost:4021/protected", "Protected resource URL")
		method           = flag.String("method", http.MethodGet, "HTTP method for the protected request")
		networkFilter    = flag.String("network", "", "Preferred payment network (optional)")
		payloadPath      = flag.String("requirements", "", "Path to payment requirements JSON (optional)")
		keystorePath     = flag.String("keystore", "", "Path to the Geth keystore JSON file")
		password         = flag.String("password", "", "Keystore password (use with caution; prefer --password-file or KEYSTORE_PASSWORD)")
		passwordFilePath = flag.String("password-file", "", "Path to a file containing the keystore password")
		requestBody      = flag.String("body", "", "Optional request body for the protected resource")
		printOnly        = flag.Bool("print-only", false, "Only print the X-PAYMENT header without calling the protected resource")
	)

	flag.Parse()

	if *keystorePath == "" {
		log.Fatal("keystore path is required (--keystore)")
	}

	passphrase, err := cliutils.ResolvePassword(*password, *passwordFilePath, false)
	if err != nil {
		log.Fatalf("failed to resolve keystore password: %v", err)
	}

	signer, err := client.NewSignerFromKeystore(*keystorePath, []byte(passphrase))
	if err != nil {
		log.Fatalf("failed to initialize signer: %v", err)
	}

	upperMethod := strings.ToUpper(*method)

	var requirements *types.PaymentRequirements
	if *payloadPath != "" {
		requirements, err = readRequirementsFromFile(*payloadPath)
		if err != nil {
			log.Fatalf("failed to read payment requirements: %v", err)
		}
	} else {
		requirements, err = fetchPaymentRequirement(*resourceURL, upperMethod, *requestBody, *networkFilter)
		if err != nil {
			log.Fatalf("failed to fetch payment requirements from server: %v", err)
		}
	}

	header, err := client.CreatePaymentHeader(signer, requirements)
	if err != nil {
		log.Fatalf("failed to create payment header: %v", err)
	}

	fmt.Printf("X-PAYMENT: %s\n", header)
	if *printOnly {
		return
	}

	req, err := newRequestWithBody(upperMethod, *resourceURL, *requestBody)
	if err != nil {
		log.Fatalf("failed to create request: %v", err)
	}
	if *requestBody != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-PAYMENT", header)

	resp, err := httpClient.Do(req)
	if err != nil {
		log.Fatalf("protected resource request failed: %v", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		log.Fatalf("failed to read response body: %v", err)
	}

	fmt.Printf("HTTP %d\n%s\n", resp.StatusCode, strings.TrimSpace(string(body)))
}

func readRequirementsFromFile(path string) (*types.PaymentRequirements, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read requirements file: %w", err)
	}

	var req types.PaymentRequirements
	if err := json.Unmarshal(data, &req); err != nil {
		return nil, fmt.Errorf("failed to parse requirements: %w", err)
	}

	return &req, nil
}

func fetchPaymentRequirement(url string, method string, body string, preferredNetwork string) (*types.PaymentRequirements, error) {
	req, err := newRequestWithBody(method, url, body)
	if err != nil {
		return nil, err
	}

	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to request resource: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusPaymentRequired {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("expected HTTP 402, got %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var paymentResp types.PaymentRequiredResponse
	if err := json.NewDecoder(resp.Body).Decode(&paymentResp); err != nil {
		return nil, fmt.Errorf("failed to decode 402 response: %w", err)
	}

	if len(paymentResp.Accepts) == 0 {
		return nil, fmt.Errorf("no payment requirements provided by server")
	}

	if preferredNetwork != "" {
		for _, req := range paymentResp.Accepts {
			if strings.EqualFold(req.Network, preferredNetwork) {
				return req, nil
			}
		}
		return nil, fmt.Errorf("no payment requirements matched network %s", preferredNetwork)
	}

	return paymentResp.Accepts[0], nil
}

func newRequestWithBody(method string, url string, body string) (*http.Request, error) {
	if body == "" {
		return http.NewRequest(method, url, nil)
	}
	return http.NewRequest(method, url, strings.NewReader(body))
}
