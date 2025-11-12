package types

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"time"
)

// ProtocolVersion represents the current x402 protocol version supported by this module.
const ProtocolVersion = 1

// Version identifies the version of this helper library.
const Version = "0.1.0"

// PaymentRequirements describes the terms a client must satisfy to access a resource.
type PaymentRequirements struct {
	Scheme            string           `json:"scheme"`
	Network           string           `json:"network"`
	MaxAmountRequired string           `json:"maxAmountRequired"`
	Resource          string           `json:"resource"`
	Description       string           `json:"description"`
	MimeType          string           `json:"mimeType"`
	PayTo             string           `json:"payTo"`
	MaxTimeoutSeconds int              `json:"maxTimeoutSeconds"`
	Asset             string           `json:"asset"`
	OutputSchema      *json.RawMessage `json:"outputSchema,omitempty"`
	Extra             *json.RawMessage `json:"extra,omitempty"`
	TermsOfServiceURL string           `json:"termsOfServiceUrl,omitempty"`
	TermsVersion      string           `json:"termsVersion,omitempty"`
}

// PaymentPayload represents the decoded payment payload carried in X-PAYMENT.
type PaymentPayload struct {
	X402Version int              `json:"x402Version"`
	Scheme      string           `json:"scheme"`
	Network     string           `json:"network"`
	Payload     *ExactEvmPayload `json:"payload"`
}

// ExactEvmPayload encapsulates the payload for an exact EVM payment.
type ExactEvmPayload struct {
	Signature     string                        `json:"signature"`
	Authorization *ExactEvmPayloadAuthorization `json:"authorization"`
}

// ExactEvmPayloadAuthorization is the EIP-3009 authorization envelope.
type ExactEvmPayloadAuthorization struct {
	From        string `json:"from"`
	To          string `json:"to"`
	Value       string `json:"value"`
	ValidAfter  string `json:"validAfter"`
	ValidBefore string `json:"validBefore"`
	Nonce       string `json:"nonce"`
}

// VerifyResponse represents the response from the facilitator verify endpoint.
type VerifyResponse struct {
	IsValid       bool    `json:"isValid"`
	InvalidReason *string `json:"invalidReason,omitempty"`
	Payer         *string `json:"payer,omitempty"`
}

// SettleResponse represents the response from the facilitator settle endpoint.
type SettleResponse struct {
	Success     bool    `json:"success"`
	ErrorReason *string `json:"errorReason,omitempty"`
	Transaction string  `json:"transaction"`
	Network     string  `json:"network"`
	Payer       *string `json:"payer,omitempty"`
}

// EncodeToBase64String encodes the settlement response to a base64 string for headers.
func (s *SettleResponse) EncodeToBase64String() (string, error) {
	jsonBytes, err := json.Marshal(s)
	if err != nil {
		return "", fmt.Errorf("failed to base64 encode the settle response: %w", err)
	}

	return base64.StdEncoding.EncodeToString(jsonBytes), nil
}

// EncodePaymentPayloadToBase64 encodes a payment payload into a base64 string suitable for X-PAYMENT.
func EncodePaymentPayloadToBase64(payload *PaymentPayload) (string, error) {
	if payload == nil {
		return "", fmt.Errorf("payload is nil")
	}

	jsonBytes, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("failed to marshal payment payload: %w", err)
	}

	return base64.StdEncoding.EncodeToString(jsonBytes), nil
}

// DecodePaymentPayloadFromBase64 decodes a base64 encoded string into a PaymentPayload.
func DecodePaymentPayloadFromBase64(encoded string) (*PaymentPayload, error) {
	decodedBytes, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("failed to decode base64 string: %w", err)
	}

	var payload PaymentPayload
	if err := json.Unmarshal(decodedBytes, &payload); err != nil {
		return nil, fmt.Errorf("failed to unmarshal payment payload: %w", err)
	}

	// Normalize to the supported protocol version after decoding.
	payload.X402Version = ProtocolVersion

	return &payload, nil
}

// SetUSDCInfo populates the Extra metadata for a USDC payment requirement.
func (p *PaymentRequirements) SetUSDCInfo(isTestnet bool) error {
	usdcInfo := map[string]any{
		"name":    "USDC",
		"version": "2",
	}

	if !isTestnet {
		usdcInfo["name"] = "USD Coin"
	}

	jsonBytes, err := json.Marshal(usdcInfo)
	if err != nil {
		return fmt.Errorf("failed to marshal USDC info: %w", err)
	}

	rawMessage := json.RawMessage(jsonBytes)
	p.Extra = &rawMessage
	return nil
}

// FacilitatorConfig describes how to connect to a facilitator service.
type FacilitatorConfig struct {
	URL               string
	Timeout           func() time.Duration
	CreateAuthHeaders func() (map[string]map[string]string, error)
}

// PaymentRequiredResponse models the 402 payment response returned by the server.
type PaymentRequiredResponse struct {
	Error       string                 `json:"error,omitempty"`
	Accepts     []*PaymentRequirements `json:"accepts"`
	X402Version int                    `json:"x402Version"`
}

// ExtraFields decodes the Extra metadata into a string map for convenience.
func (p *PaymentRequirements) ExtraFields() (map[string]string, error) {
	if p.Extra == nil {
		return map[string]string{}, nil
	}

	var raw map[string]any
	if err := json.Unmarshal(*p.Extra, &raw); err != nil {
		return nil, fmt.Errorf("failed to decode payment requirements extra: %w", err)
	}

	fields := make(map[string]string, len(raw))
	for key, value := range raw {
		switch v := value.(type) {
		case string:
			fields[key] = v
		case float64:
			fields[key] = strconv.FormatInt(int64(v), 10)
		case bool:
			fields[key] = strconv.FormatBool(v)
		default:
			encoded, err := json.Marshal(v)
			if err != nil {
				return nil, fmt.Errorf("failed to re-encode extra field %q: %w", key, err)
			}
			fields[key] = string(encoded)
		}
	}

	return fields, nil
}
