package facilitatorclient

import (
	"fmt"
	"net/url"
	"os"
	"sort"
	"strings"

	"github.com/coinbase/cdp-sdk/go/auth"
	"github.com/donaldknoller/x402ize/pkg/types"
)

const (
	// CoinbaseBaseURL is the hostname for Coinbase's CDP APIs.
	CoinbaseBaseURL = "https://api.cdp.coinbase.com"
	// CoinbaseRoute is the base path for x402 facilitator endpoints.
	CoinbaseRoute = "/platform/v2/x402"
	// CoinbaseDefaultURL is the fully qualified x402 facilitator endpoint.
	CoinbaseDefaultURL = CoinbaseBaseURL + CoinbaseRoute
)

// CoinbaseFacilitatorConfig builds a facilitator config that talks to Coinbase.
func CoinbaseFacilitatorConfig(apiKeyID, apiKeySecret string) *types.FacilitatorConfig {
	return &types.FacilitatorConfig{
		URL:               CoinbaseDefaultURL,
		CreateAuthHeaders: CreateCdpAuthHeaders(apiKeyID, apiKeySecret),
	}
}

// CreateCdpAuthHeaders produces per-request Authorization headers for verify/settle calls.
func CreateCdpAuthHeaders(apiKeyID, apiKeySecret string) func() (map[string]map[string]string, error) {
	return func() (map[string]map[string]string, error) {
		id := apiKeyID
		secret := apiKeySecret

		if id == "" {
			id = os.Getenv("CDP_API_KEY_ID")
		}
		if secret == "" {
			secret = os.Getenv("CDP_API_KEY_SECRET")
		}

		if id == "" || secret == "" {
			return nil, fmt.Errorf("missing credentials: CDP_API_KEY_ID and CDP_API_KEY_SECRET must be set")
		}

		verifyHeader, err := CreateAuthHeader(id, secret, CoinbaseBaseURL, fmt.Sprintf("%s/verify", CoinbaseRoute))
		if err != nil {
			return nil, fmt.Errorf("failed to create verify auth header: %w", err)
		}

		settleHeader, err := CreateAuthHeader(id, secret, CoinbaseBaseURL, fmt.Sprintf("%s/settle", CoinbaseRoute))
		if err != nil {
			return nil, fmt.Errorf("failed to create settle auth header: %w", err)
		}

		correlation := CreateCorrelationHeader()

		return map[string]map[string]string{
			"verify": {
				"Authorization":       verifyHeader,
				"Correlation-Context": correlation,
			},
			"settle": {
				"Authorization":       settleHeader,
				"Correlation-Context": correlation,
			},
		}, nil
	}
}

// CreateAuthHeader signs a JWT for the Coinbase API given host/path details.
func CreateAuthHeader(apiKeyID, apiKeySecret, requestHost, requestPath string) (string, error) {
	host := strings.TrimPrefix(requestHost, "https://")
	host = strings.TrimPrefix(host, "http://")

	token, err := auth.GenerateJWT(auth.JwtOptions{
		KeyID:         apiKeyID,
		KeySecret:     apiKeySecret,
		RequestMethod: "POST",
		RequestHost:   host,
		RequestPath:   requestPath,
	})
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("Bearer %s", token), nil
}

// CreateCorrelationHeader creates a Correlation-Context header matching Coinbase expectations.
func CreateCorrelationHeader() string {
	data := map[string]string{
		"sdk_version":    types.Version,
		"sdk_language":   "go",
		"source":         "x402",
		"source_version": types.Version,
	}

	keys := make([]string, 0, len(data))
	for key := range data {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(data))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s=%s", key, url.QueryEscape(data[key])))
	}

	return strings.Join(parts, ",")
}
