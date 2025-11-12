package x402echo

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"strings"

	"github.com/donaldknoller/x402ize/pkg/facilitatorclient"
	"github.com/donaldknoller/x402ize/pkg/types"
	"github.com/labstack/echo/v4"
)

const (
	x402Version     = types.ProtocolVersion
	defaultMimeType = "application/json"
)

// MiddlewareOptions captures configuration options for the payment middleware.
type MiddlewareOptions struct {
	Description       string
	MaxTimeoutSeconds int
	OutputSchema      *json.RawMessage
	FacilitatorConfig *types.FacilitatorConfig
	Testnet           bool
	Resource          string
	ResourceRootURL   string
	TermsOfServiceURL string
	TermsVersion      string
}

// Option represents a functional option for configuring the middleware.
type Option func(*MiddlewareOptions)

// WithDescription sets the payment requirement description.
func WithDescription(description string) Option {
	return func(options *MiddlewareOptions) {
		options.Description = description
	}
}

// WithMaxTimeoutSeconds sets the maximum timeout accepted by the paywall.
func WithMaxTimeoutSeconds(maxTimeoutSeconds int) Option {
	return func(options *MiddlewareOptions) {
		options.MaxTimeoutSeconds = maxTimeoutSeconds
	}
}

// WithOutputSchema sets the optional output schema blob.
func WithOutputSchema(outputSchema *json.RawMessage) Option {
	return func(options *MiddlewareOptions) {
		options.OutputSchema = outputSchema
	}
}

// WithFacilitatorConfig overrides the facilitator configuration.
func WithFacilitatorConfig(config *types.FacilitatorConfig) Option {
	return func(options *MiddlewareOptions) {
		options.FacilitatorConfig = config
	}
}

// WithTestnet toggles whether the middleware should use Base Sepolia defaults.
func WithTestnet(testnet bool) Option {
	return func(options *MiddlewareOptions) {
		options.Testnet = testnet
	}
}

// WithResource sets the resource identifier advertised in the requirements.
func WithResource(resource string) Option {
	return func(options *MiddlewareOptions) {
		options.Resource = resource
	}
}

// WithResourceRootURL sets the base URL prepended to request paths when Resource is unset.
func WithResourceRootURL(resourceRootURL string) Option {
	return func(options *MiddlewareOptions) {
		options.ResourceRootURL = resourceRootURL
	}
}

func WithTermsOfService(url, version string) Option {
	return func(options *MiddlewareOptions) {
		options.TermsOfServiceURL = url
		options.TermsVersion = version
	}
}

// PaymentMiddleware returns an Echo middleware enforcing x402 payments for a resource server.
func PaymentMiddleware(amount *big.Float, address string, opts ...Option) echo.MiddlewareFunc {
	options := &MiddlewareOptions{
		FacilitatorConfig: &types.FacilitatorConfig{
			URL: facilitatorclient.DefaultFacilitatorURL,
		},
		MaxTimeoutSeconds: 60,
		Testnet:           true,
	}

	for _, opt := range opts {
		opt(options)
	}

	maxAmountRequired := "0"
	if amount != nil {
		if value, _ := new(big.Float).Mul(amount, big.NewFloat(1e6)).Int(nil); value != nil {
			maxAmountRequired = value.String()
		}
	}

	client := facilitatorclient.New(options.FacilitatorConfig)

	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			var (
				network     = "base"
				usdcAddress = "0x833589fCD6eDb6E08f4c7C32D4f71b54bdA02913"
			)

			if options.Testnet {
				network = "base-sepolia"
				usdcAddress = "0x036CbD53842c5426634e7929541eC2318f3dCF7e"
			}

			resource := options.Resource
			if resource == "" {
				resource = c.Request().URL.Path
				if options.ResourceRootURL != "" {
					resource = strings.TrimSuffix(options.ResourceRootURL, "/") + resource
				}
			}

			paymentRequirements := &types.PaymentRequirements{
				Scheme:            "exact",
				Network:           network,
				MaxAmountRequired: maxAmountRequired,
				Resource:          resource,
				Description:       options.Description,
				MimeType:          defaultMimeType,
				PayTo:             address,
				MaxTimeoutSeconds: options.MaxTimeoutSeconds,
				Asset:             usdcAddress,
				OutputSchema:      options.OutputSchema,
				Extra:             nil,
				TermsOfServiceURL: options.TermsOfServiceURL,
				TermsVersion:      options.TermsVersion,
			}

			if err := paymentRequirements.SetUSDCInfo(options.Testnet); err != nil {
				return respondInternalError(c, fmt.Errorf("failed to set USDC info: %w", err))
			}

			paymentHeader := c.Request().Header.Get("X-PAYMENT")
			paymentPayload, err := types.DecodePaymentPayloadFromBase64(paymentHeader)
			if err != nil {
				return respondPaymentRequired(c, paymentRequirements, "X-PAYMENT header is required")
			}
			paymentPayload.X402Version = x402Version

			verifyResp, err := client.Verify(paymentPayload, paymentRequirements)
			if err != nil {
				return respondInternalError(c, fmt.Errorf("failed to verify payment: %w", err))
			}

			if !verifyResp.IsValid {
				reason := "payment verification failed"
				if verifyResp.InvalidReason != nil && *verifyResp.InvalidReason != "" {
					reason = *verifyResp.InvalidReason
				}
				return respondPaymentRequired(c, paymentRequirements, reason)
			}

			recorder := newResponseRecorder(c.Response().Writer)
			c.Response().Writer = recorder
			c.Response().Committed = false
			defer func() {
				c.Response().Writer = recorder.orig
			}()

			if err := next(c); err != nil {
				return err
			}

			status := recorder.status
			if status == 0 {
				status = c.Response().Status
			}
			if status == 0 {
				status = http.StatusOK
			}
			recorder.status = status

			if status >= 400 {
				return flushCapturedResponse(c, recorder)
			}

			settleResp, err := client.Settle(paymentPayload, paymentRequirements)
			if err != nil {
				restoreResponseWriter(c, recorder)
				return respondPaymentRequired(c, paymentRequirements, err.Error())
			}

			settleHeader, err := settleResp.EncodeToBase64String()
			if err != nil {
				restoreResponseWriter(c, recorder)
				return respondInternalError(c, fmt.Errorf("failed to encode settlement response: %w", err))
			}

			c.Response().Header().Set("X-PAYMENT-RESPONSE", settleHeader)
			return flushCapturedResponse(c, recorder)
		}
	}
}

func respondPaymentRequired(c echo.Context, requirements *types.PaymentRequirements, message string) error {
	response := map[string]any{
		"error":       message,
		"accepts":     []*types.PaymentRequirements{requirements},
		"x402Version": x402Version,
	}

	return c.JSON(http.StatusPaymentRequired, response)
}

func respondInternalError(c echo.Context, err error) error {
	return c.JSON(http.StatusInternalServerError, map[string]any{
		"error":       err.Error(),
		"x402Version": x402Version,
	})
}

type responseRecorder struct {
	orig        http.ResponseWriter
	body        bytes.Buffer
	status      int
	wroteHeader bool
}

func newResponseRecorder(orig http.ResponseWriter) *responseRecorder {
	return &responseRecorder{
		orig:   orig,
		status: http.StatusOK,
	}
}

func (r *responseRecorder) Header() http.Header {
	return r.orig.Header()
}

func (r *responseRecorder) WriteHeader(code int) {
	if !r.wroteHeader {
		r.status = code
		r.wroteHeader = true
	}
}

func (r *responseRecorder) Write(b []byte) (int, error) {
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	return r.body.Write(b)
}

func (r *responseRecorder) WriteString(s string) (int, error) {
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	return r.body.WriteString(s)
}

func (r *responseRecorder) Flush() {
	if flusher, ok := r.orig.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (r *responseRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	type hijacker interface {
		Hijack() (net.Conn, *bufio.ReadWriter, error)
	}
	if hj, ok := r.orig.(hijacker); ok {
		return hj.Hijack()
	}
	return nil, nil, fmt.Errorf("hijack not supported")
}

func flushCapturedResponse(c echo.Context, recorder *responseRecorder) error {
	restoreResponseWriter(c, recorder)

	status := recorder.status
	if status == 0 {
		status = http.StatusOK
	}

	c.Response().Status = status
	c.Response().WriteHeader(status)

	if recorder.body.Len() > 0 {
		if _, err := c.Response().Writer.Write(recorder.body.Bytes()); err != nil {
			return err
		}
	}

	return nil
}

func restoreResponseWriter(c echo.Context, recorder *responseRecorder) {
	c.Response().Writer = recorder.orig
	c.Response().Committed = false
}
