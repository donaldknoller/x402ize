package types

import (
	"fmt"
)

// Known chain IDs for supported networks.
var evmNetworkToChainID = map[string]int64{
	"base-sepolia":   84532,
	"base":           8453,
	"avalanche-fuji": 43113,
	"avalanche":      43114,
	"iotex":          4689,
	"sei":            1329,
	"sei-testnet":    1328,
	"polygon":        137,
	"polygon-amoy":   80002,
	"peaq":           3338,
}

// ChainIDForNetwork returns the chain ID for a supported network.
func ChainIDForNetwork(network string) (int64, error) {
	if id, ok := evmNetworkToChainID[network]; ok {
		return id, nil
	}
	return 0, fmt.Errorf("unsupported network: %s", network)
}
