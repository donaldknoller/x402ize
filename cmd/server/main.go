package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/donaldknoller/x402ize/internal/config"
	"github.com/donaldknoller/x402ize/pkg/x402echo"
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
)

func main() {
	cfgPath := os.Getenv("X402_CONFIG")
	if cfgPath == "" {
		cfgPath = "config.yaml"
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		log.Fatalf("failed to load config: %v", err)
	}

	e := echo.New()
	e.HideBanner = true
	e.HidePort = true
	e.Use(middleware.Recover())

	registerEndpoints(e, cfg)

	e.GET("/health", func(c echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{
			"status":    "healthy",
			"timestamp": time.Now().UTC().Format(time.RFC3339),
			"server":    "echo",
		})
	})

	addr := fmt.Sprintf("%s:%d", cfg.Server.Address, cfg.Server.Port)
	log.Printf("Starting Echo server on %s with %d gated endpoints", addr, len(cfg.Endpoints))

	if err := e.Start(addr); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("server error: %v", err)
	}
}

func registerEndpoints(e *echo.Echo, cfg *config.Config) {
	facilitator := cfg.Facilitator.ToTypesConfig()

	for _, ep := range cfg.Endpoints {
		amount, err := ep.Paywall.AmountFloat()
		if err != nil {
			log.Fatalf("invalid amount for %s: %v", ep.Name, err)
		}

		opts := []x402echo.Option{
			x402echo.WithTestnet(ep.Paywall.Testnet),
		}

		if ep.Paywall.Description != "" {
			opts = append(opts, x402echo.WithDescription(ep.Paywall.Description))
		}
		if ep.Paywall.MaxTimeoutSeconds > 0 {
			opts = append(opts, x402echo.WithMaxTimeoutSeconds(ep.Paywall.MaxTimeoutSeconds))
		}
		if ep.Paywall.Resource != "" {
			opts = append(opts, x402echo.WithResource(ep.Paywall.Resource))
		}
		if ep.Paywall.ResourceRootURL != "" {
			opts = append(opts, x402echo.WithResourceRootURL(ep.Paywall.ResourceRootURL))
		}
		if ep.Paywall.TermsOfServiceURL != "" || ep.Paywall.TermsVersion != "" {
			opts = append(opts, x402echo.WithTermsOfService(ep.Paywall.TermsOfServiceURL, ep.Paywall.TermsVersion))
		}
		if facilitator != nil {
			opts = append(opts, x402echo.WithFacilitatorConfig(facilitator))
		}

		handler := createEndpointHandler(ep)

		method := strings.ToUpper(ep.Method)
		e.Add(method, ep.Path, handler, x402echo.PaymentMiddleware(amount, ep.Paywall.PayTo, opts...))
		log.Printf("Registered %s %s (testnet=%t) -> payTo %s", method, ep.Path, ep.Paywall.Testnet, ep.Paywall.PayTo)
	}
}

var proxyClient = &http.Client{
	Timeout: 20 * time.Second,
}

func createEndpointHandler(ep config.EndpointConfig) echo.HandlerFunc {
	return func(c echo.Context) error {
		target, err := resolveUpstream(ep, c.Request())
		if err != nil {
			return c.JSON(http.StatusOK, map[string]any{
				"endpoint":  ep.Name,
				"path":      ep.Path,
				"message":   ep.Response.Message,
				"timestamp": time.Now().UTC().Format(time.RFC3339),
			})
		}

		bodyBytes, err := io.ReadAll(c.Request().Body)
		if err != nil {
			return echo.NewHTTPError(http.StatusBadGateway, "failed to read request body")
		}
		c.Request().Body = io.NopCloser(bytes.NewBuffer(bodyBytes))

		upstreamReq, err := http.NewRequest(c.Request().Method, target, bytes.NewReader(bodyBytes))
		if err != nil {
			return echo.NewHTTPError(http.StatusBadGateway, "failed to build upstream request")
		}
		copyHeaders(upstreamReq.Header, c.Request().Header)

		resp, err := proxyClient.Do(upstreamReq)
		if err != nil {
			return echo.NewHTTPError(http.StatusBadGateway, fmt.Sprintf("upstream request failed: %v", err))
		}
		defer resp.Body.Close()

		for key, values := range resp.Header {
			for _, value := range values {
				c.Response().Header().Add(key, value)
			}
		}

		c.Response().WriteHeader(resp.StatusCode)
		if _, err := io.Copy(c.Response().Writer, resp.Body); err != nil {
			return err
		}

		return nil
	}
}

func resolveUpstream(ep config.EndpointConfig, req *http.Request) (string, error) {
	if ep.Upstream != "" {
		return appendQuery(ep.Upstream, req.URL.RawQuery), nil
	}

	base := strings.TrimSpace(ep.Paywall.ResourceRootURL)
	if base == "" {
		return "", fmt.Errorf("no upstream configured")
	}

	originalBase := base
	baseURL, err := url.Parse(base)
	if err != nil {
		return "", err
	}

	shouldAppendPath := baseURL.Path == "" || strings.HasSuffix(originalBase, "/")
	if shouldAppendPath && req.URL.Path != "" {
		baseURL.Path = strings.TrimSuffix(baseURL.Path, "/") + req.URL.Path
	}

	if baseURL.RawQuery == "" {
		baseURL.RawQuery = req.URL.RawQuery
	} else if req.URL.RawQuery != "" {
		baseURL.RawQuery = baseURL.RawQuery + "&" + req.URL.RawQuery
	}

	return baseURL.String(), nil
}

func appendQuery(base, query string) string {
	if query == "" {
		return base
	}
	if strings.Contains(base, "?") {
		return base + "&" + query
	}
	return base + "?" + query
}

func copyHeaders(dst, src http.Header) {
	for key, values := range src {
		if strings.EqualFold(key, "Host") {
			continue
		}
		for _, value := range values {
			dst.Add(key, value)
		}
	}
}
