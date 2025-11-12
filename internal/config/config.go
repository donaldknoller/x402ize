package config

import (
	"fmt"
	"math/big"
	"os"
	"strings"
	"time"

	"github.com/donaldknoller/x402ize/pkg/facilitatorclient"
	"github.com/donaldknoller/x402ize/pkg/types"
	"gopkg.in/yaml.v3"
)

// Config captures the YAML configuration for the Echo x402 server.
type Config struct {
	Server      ServerConfig      `yaml:"server"`
	Facilitator FacilitatorConfig `yaml:"facilitator"`
	Endpoints   []EndpointConfig  `yaml:"endpoints"`
}

// ServerConfig contains HTTP server settings.
type ServerConfig struct {
	Address string `yaml:"address"`
	Port    int    `yaml:"port"`
}

// EndpointConfig represents a gated route definition.
type EndpointConfig struct {
	Name     string                 `yaml:"name"`
	Path     string                 `yaml:"path"`
	Method   string                 `yaml:"method"`
	Response EndpointResponseConfig `yaml:"response"`
	Upstream string                 `yaml:"upstreamURL"`
	Paywall  PaywallConfig          `yaml:"paywall"`
}

// EndpointResponseConfig defines the JSON returned when access is granted.
type EndpointResponseConfig struct {
	Message string `yaml:"message"`
}

// PaywallConfig captures x402 middleware settings.
type PaywallConfig struct {
	Amount            string `yaml:"amount"`
	PayTo             string `yaml:"payTo"`
	Description       string `yaml:"description"`
	ResourceRootURL   string `yaml:"resourceRootURL"`
	Resource          string `yaml:"resource"`
	MaxTimeoutSeconds int    `yaml:"maxTimeoutSeconds"`
	Testnet           bool   `yaml:"testnet"`
	TermsOfServiceURL string `yaml:"termsOfServiceURL"`
	TermsVersion      string `yaml:"termsVersion"`
}

// FacilitatorConfig defines facilitator connectivity parameters.
type FacilitatorConfig struct {
	URL            string `yaml:"url"`
	TimeoutSeconds int    `yaml:"timeoutSeconds"`
	UseCoinbase    bool   `yaml:"useCoinbase"`
	APIKeyID       string `yaml:"apiKeyID"`
	APIKeySecret   string `yaml:"apiKeySecret"`
}

// Load reads and parses configuration from the provided path.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read config %q: %w", path, err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("failed to parse config %q: %w", path, err)
	}

	cfg.applyDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	return &cfg, nil
}

// Validate enforces required configuration fields.
func (c *Config) Validate() error {
	if len(c.Endpoints) == 0 {
		return fmt.Errorf("at least one endpoint must be configured")
	}

	for idx := range c.Endpoints {
		ep := c.Endpoints[idx]
		if strings.TrimSpace(ep.Path) == "" {
			return fmt.Errorf("endpoint %d is missing path", idx)
		}
		if err := ep.Paywall.Validate(); err != nil {
			return fmt.Errorf("endpoint %s paywall invalid: %w", ep.Name, err)
		}
	}

	return nil
}

// AmountFloat parses the configured amount into a big.Float.
func (p PaywallConfig) AmountFloat() (*big.Float, error) {
	if p.Amount == "" {
		return nil, fmt.Errorf("paywall.amount is required")
	}

	value, _, err := big.ParseFloat(p.Amount, 10, 256, big.ToNearestEven)
	if err != nil {
		return nil, fmt.Errorf("invalid paywall.amount %q: %w", p.Amount, err)
	}

	return value, nil
}

// Validate ensures required paywall fields exist.
func (p PaywallConfig) Validate() error {
	if p.Amount == "" {
		return fmt.Errorf("amount is required")
	}
	if p.PayTo == "" {
		return fmt.Errorf("payTo is required")
	}
	return nil
}

// ToTypesConfig converts the facilitator configuration into the shared types representation.
func (f FacilitatorConfig) ToTypesConfig() *types.FacilitatorConfig {
	useCoinbase := f.UseCoinbase || f.APIKeyID != "" || f.APIKeySecret != ""

	if !useCoinbase && f.URL == "" && f.TimeoutSeconds <= 0 {
		return nil
	}

	cfg := &types.FacilitatorConfig{
		URL: f.URL,
	}

	if useCoinbase {
		if cfg.URL == "" {
			cfg.URL = facilitatorclient.CoinbaseDefaultURL
		}
		cfg.CreateAuthHeaders = facilitatorclient.CreateCdpAuthHeaders(f.APIKeyID, f.APIKeySecret)
	}

	if f.TimeoutSeconds > 0 {
		timeout := time.Duration(f.TimeoutSeconds) * time.Second
		cfg.Timeout = func() time.Duration {
			return timeout
		}
	}

	return cfg
}

func (c *Config) applyDefaults() {
	if c.Server.Address == "" {
		c.Server.Address = "0.0.0.0"
	}
	if c.Server.Port == 0 {
		c.Server.Port = 4021
	}

	for i := range c.Endpoints {
		ep := &c.Endpoints[i]
		if ep.Name == "" {
			ep.Name = fmt.Sprintf("endpoint-%d", i)
		}
		if ep.Method == "" {
			ep.Method = "GET"
		}
		if ep.Response.Message == "" {
			ep.Response.Message = fmt.Sprintf("Access granted to %s", ep.Path)
		}
		ep.Paywall.applyDefaults()
	}
}

func (p *PaywallConfig) applyDefaults() {
	if p.MaxTimeoutSeconds == 0 {
		p.MaxTimeoutSeconds = 60
	}
}
