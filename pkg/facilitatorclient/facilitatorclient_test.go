package facilitatorclient

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/donaldknoller/x402ize/pkg/types"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestClientVerifyAndSettle(t *testing.T) {
	var (
		verifyCalls atomic.Int32
		settleCalls atomic.Int32
	)

	client := &Client{
		URL: "http://facilitator",
		HTTPClient: &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				action := strings.TrimPrefix(req.URL.Path, "/")
				if req.Method != http.MethodPost {
					t.Fatalf("unexpected method %s", req.Method)
				}
				if got := req.Header.Get("Authorization"); got != "Bearer token-"+action {
					t.Fatalf("missing auth header for %s: %s", action, got)
				}
				if got := req.Header.Get("Correlation-Context"); got == "" {
					t.Fatalf("missing correlation header")
				}

				var body struct {
					Version      int                        `json:"x402Version"`
					Payload      *types.PaymentPayload      `json:"paymentPayload"`
					Requirements *types.PaymentRequirements `json:"paymentRequirements"`
				}
				if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
					t.Fatalf("failed to decode body: %v", err)
				}
				if body.Version != types.ProtocolVersion {
					t.Fatalf("unexpected version %d", body.Version)
				}
				if body.Payload == nil || body.Requirements == nil {
					t.Fatalf("missing payload or requirements")
				}

				var respBody any
				switch action {
				case "verify":
					verifyCalls.Add(1)
					respBody = types.VerifyResponse{IsValid: true}
				case "settle":
					settleCalls.Add(1)
					respBody = types.SettleResponse{
						Success:     true,
						Transaction: "0xdeadbeef",
						Network:     "base",
					}
				default:
					t.Fatalf("unexpected action %s", action)
				}

				payload, err := json.Marshal(respBody)
				if err != nil {
					t.Fatalf("failed to marshal response: %v", err)
				}

				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(string(payload))),
					Header:     make(http.Header),
					Request:    req,
				}, nil
			}),
		},
		CreateAuthHeaders: func() (map[string]map[string]string, error) {
			return map[string]map[string]string{
				"verify": {
					"Authorization":       "Bearer token-verify",
					"Correlation-Context": "context-verify",
				},
				"settle": {
					"Authorization":       "Bearer token-settle",
					"Correlation-Context": "context-settle",
				},
			}, nil
		},
	}

	requirements := &types.PaymentRequirements{
		Scheme:            "exact",
		Network:           "base",
		MaxAmountRequired: "100",
		PayTo:             "0xabc",
		Asset:             "0xdef",
	}

	payload := &types.PaymentPayload{
		X402Version: types.ProtocolVersion,
		Scheme:      "exact",
		Network:     "base",
		Payload: &types.ExactEvmPayload{
			Signature: "sig",
			Authorization: &types.ExactEvmPayloadAuthorization{
				From:        "0xabc",
				To:          "0xdef",
				Value:       "100",
				ValidAfter:  "1",
				ValidBefore: "2",
				Nonce:       "0x01",
			},
		},
	}

	verifyResp, err := client.Verify(payload, requirements)
	if err != nil {
		t.Fatalf("verify failed: %v", err)
	}
	if !verifyResp.IsValid {
		t.Fatalf("expected verify to be valid")
	}

	settleResp, err := client.Settle(payload, requirements)
	if err != nil {
		t.Fatalf("settle failed: %v", err)
	}
	if !settleResp.Success || settleResp.Transaction == "" {
		t.Fatalf("unexpected settle response: %+v", settleResp)
	}

	if verifyCalls.Load() != 1 || settleCalls.Load() != 1 {
		t.Fatalf("unexpected call counts verify=%d settle=%d", verifyCalls.Load(), settleCalls.Load())
	}
}

func TestClientVerifyHandlesErrorResponse(t *testing.T) {
	client := &Client{
		URL: "http://facilitator",
		HTTPClient: &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusBadGateway,
					Body:       io.NopCloser(strings.NewReader("boom")),
					Header:     make(http.Header),
					Request:    req,
				}, nil
			}),
		},
	}

	_, err := client.Verify(&types.PaymentPayload{}, &types.PaymentRequirements{})
	if err == nil || !strings.Contains(err.Error(), "failed to verify payment") {
		t.Fatalf("expected verify error, got %v", err)
	}
}

func TestCreateCdpAuthHeadersMissingSecrets(t *testing.T) {
	headersFunc := CreateCdpAuthHeaders("", "")
	if _, err := headersFunc(); err == nil {
		t.Fatalf("expected error when secrets missing")
	}
}

func TestCreateCorrelationHeaderDeterministic(t *testing.T) {
	first := CreateCorrelationHeader()
	second := CreateCorrelationHeader()
	if first == "" || first != second {
		t.Fatalf("expected deterministic correlation header, got %q and %q", first, second)
	}
	if strings.Contains(first, "  ") {
		t.Fatalf("unexpected spacing in header: %s", first)
	}
}
