package facilitatorclient

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/donaldknoller/x402ize/pkg/types"
)

// DefaultFacilitatorURL is the default URL for the x402 facilitator service.
const DefaultFacilitatorURL = "https://x402.org/facilitator"

// Client represents a facilitator client for verifying and settling payments.
type Client struct {
	URL               string
	HTTPClient        *http.Client
	CreateAuthHeaders func() (map[string]map[string]string, error)
}

// New creates a new facilitator client from the provided configuration.
func New(config *types.FacilitatorConfig) *Client {
	if config == nil {
		config = &types.FacilitatorConfig{
			URL: DefaultFacilitatorURL,
		}
	}

	if config.URL == "" {
		config.URL = DefaultFacilitatorURL
	}

	httpCli := &http.Client{}
	if config.Timeout != nil {
		httpCli.Timeout = config.Timeout()
	}

	return &Client{
		URL:               config.URL,
		HTTPClient:        httpCli,
		CreateAuthHeaders: config.CreateAuthHeaders,
	}
}

// Verify sends a payment verification request to the facilitator.
func (c *Client) Verify(payload *types.PaymentPayload, requirements *types.PaymentRequirements) (*types.VerifyResponse, error) {
	var verifyResp types.VerifyResponse
	if err := c.do("verify", payload, requirements, &verifyResp); err != nil {
		return nil, err
	}
	return &verifyResp, nil
}

// Settle sends a payment settlement request to the facilitator.
func (c *Client) Settle(payload *types.PaymentPayload, requirements *types.PaymentRequirements) (*types.SettleResponse, error) {
	var settleResp types.SettleResponse
	if err := c.do("settle", payload, requirements, &settleResp); err != nil {
		return nil, err
	}
	return &settleResp, nil
}

func (c *Client) do(action string, payload *types.PaymentPayload, requirements *types.PaymentRequirements, result any) error {
	if payload == nil {
		return fmt.Errorf("payment payload is nil")
	}
	if requirements == nil {
		return fmt.Errorf("payment requirements are nil")
	}

	jsonBody, err := json.Marshal(map[string]any{
		"x402Version":         types.ProtocolVersion,
		"paymentPayload":      payload,
		"paymentRequirements": requirements,
	})
	if err != nil {
		return fmt.Errorf("failed to marshal %s request body: %w", action, err)
	}

	req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/%s", c.URL, action), bytes.NewBuffer(jsonBody))
	if err != nil {
		return fmt.Errorf("failed to build %s request: %w", action, err)
	}
	req.Header.Set("Content-Type", "application/json")

	if err := c.applyAuthHeaders(req.Header, action); err != nil {
		return fmt.Errorf("failed to create %s auth headers: %w", action, err)
	}

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send %s request: %w", action, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("failed to %s payment: %s - %s", action, resp.Status, strings.TrimSpace(string(body)))
	}

	if err := json.NewDecoder(resp.Body).Decode(result); err != nil {
		return fmt.Errorf("failed to decode %s response: %w", action, err)
	}

	return nil
}

func (c *Client) applyAuthHeaders(header http.Header, action string) error {
	if c.CreateAuthHeaders == nil {
		return nil
	}

	headers, err := c.CreateAuthHeaders()
	if err != nil {
		return err
	}

	if actionHeaders, ok := headers[action]; ok {
		for key, value := range actionHeaders {
			header.Set(key, value)
		}
	}

	return nil
}
