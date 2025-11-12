package client

import (
	"crypto/ecdsa"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math/big"
	"os"
	"strings"
	"time"

	"github.com/donaldknoller/x402ize/pkg/types"
	"github.com/ethereum/go-ethereum/accounts/keystore"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	gethmath "github.com/ethereum/go-ethereum/common/math"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/signer/core/apitypes"
)

const (
	defaultValidAfterOffset = -10 * time.Minute
	defaultTimeoutSeconds   = 60
)

// Signer encapsulates EIP-712 signing capabilities.
type Signer interface {
	Address() common.Address
	SignTypedData(data *apitypes.TypedData) (string, error)
}

// GethKeystoreSigner implements Signer backed by a Geth/keystore file.
type GethKeystoreSigner struct {
	privateKey *ecdsa.PrivateKey
	address    common.Address
}

// NewSignerFromKeystore decrypts a keystore file using the provided password.
func NewSignerFromKeystore(path string, password []byte) (*GethKeystoreSigner, error) {
	jsonBytes, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read keystore file: %w", err)
	}

	key, err := keystore.DecryptKey(jsonBytes, string(password))
	if err != nil {
		return nil, fmt.Errorf("failed to decrypt keystore: %w", err)
	}

	return &GethKeystoreSigner{
		privateKey: key.PrivateKey,
		address:    key.Address,
	}, nil
}

// Address returns the signer address.
func (s *GethKeystoreSigner) Address() common.Address {
	return s.address
}

// SignTypedData signs typed data per EIP-712.
func (s *GethKeystoreSigner) SignTypedData(data *apitypes.TypedData) (string, error) {
	if data == nil {
		return "", fmt.Errorf("typed data is nil")
	}

	hash, _, err := apitypes.TypedDataAndHash(*data)
	if err != nil {
		return "", fmt.Errorf("failed to hash typed data: %w", err)
	}

	signature, err := crypto.Sign(hash, s.privateKey)
	if err != nil {
		return "", fmt.Errorf("failed to sign typed data: %w", err)
	}

	// Adjust V component to Ethereum canonical 27/28 if necessary.
	if signature[64] < 27 {
		signature[64] += 27
	}

	return hexutil.Encode(signature), nil
}

// PreparePaymentPayload creates an unsigned payment payload from requirements.
func PreparePaymentPayload(from common.Address, requirements *types.PaymentRequirements) (*types.PaymentPayload, error) {
	if requirements == nil {
		return nil, fmt.Errorf("payment requirements are nil")
	}
	if strings.ToLower(requirements.Scheme) != "exact" {
		return nil, fmt.Errorf("unsupported scheme: %s", requirements.Scheme)
	}
	if !common.IsHexAddress(requirements.PayTo) {
		return nil, fmt.Errorf("invalid payTo address: %s", requirements.PayTo)
	}
	if !common.IsHexAddress(requirements.Asset) {
		return nil, fmt.Errorf("invalid asset address: %s", requirements.Asset)
	}

	maxTimeout := requirements.MaxTimeoutSeconds
	if maxTimeout <= 0 {
		maxTimeout = defaultTimeoutSeconds
	}

	now := time.Now()
	validAfter := now.Add(defaultValidAfterOffset).Unix()
	validBefore := now.Add(time.Duration(maxTimeout) * time.Second).Unix()

	nonce, err := randomNonce()
	if err != nil {
		return nil, err
	}

	payload := &types.PaymentPayload{
		X402Version: types.ProtocolVersion,
		Scheme:      requirements.Scheme,
		Network:     requirements.Network,
		Payload: &types.ExactEvmPayload{
			Signature: "",
			Authorization: &types.ExactEvmPayloadAuthorization{
				From:        from.Hex(),
				To:          requirements.PayTo,
				Value:       requirements.MaxAmountRequired,
				ValidAfter:  fmt.Sprintf("%d", validAfter),
				ValidBefore: fmt.Sprintf("%d", validBefore),
				Nonce:       nonce,
			},
		},
	}

	return payload, nil
}

// SignPaymentPayload populates the payload signature using the provided signer.
func SignPaymentPayload(signer Signer, payload *types.PaymentPayload, requirements *types.PaymentRequirements) error {
	if signer == nil {
		return fmt.Errorf("signer is nil")
	}
	if payload == nil || payload.Payload == nil || payload.Payload.Authorization == nil {
		return fmt.Errorf("payment payload is incomplete")
	}
	if requirements == nil {
		return fmt.Errorf("payment requirements are nil")
	}

	auth := payload.Payload.Authorization
	typedData, err := buildAuthorizationTypedData(requirements, auth)
	if err != nil {
		return err
	}

	signature, err := signer.SignTypedData(typedData)
	if err != nil {
		return err
	}

	payload.Payload.Signature = signature
	return nil
}

// CreatePaymentHeader prepares, signs, and base64-encodes a payment header.
func CreatePaymentHeader(signer Signer, requirements *types.PaymentRequirements) (string, error) {
	payload, err := PreparePaymentPayload(signer.Address(), requirements)
	if err != nil {
		return "", err
	}

	if err := SignPaymentPayload(signer, payload, requirements); err != nil {
		return "", err
	}

	return types.EncodePaymentPayloadToBase64(payload)
}

func buildAuthorizationTypedData(requirements *types.PaymentRequirements, auth *types.ExactEvmPayloadAuthorization) (*apitypes.TypedData, error) {
	fields, err := requirements.ExtraFields()
	if err != nil {
		return nil, err
	}
	name := fields["name"]
	version := fields["version"]

	chainID, err := types.ChainIDForNetwork(requirements.Network)
	if err != nil {
		return nil, err
	}

	value, ok := new(big.Int).SetString(auth.Value, 10)
	if !ok {
		return nil, fmt.Errorf("invalid authorization value %q", auth.Value)
	}
	validAfter, ok := new(big.Int).SetString(auth.ValidAfter, 10)
	if !ok {
		return nil, fmt.Errorf("invalid validAfter %q", auth.ValidAfter)
	}
	validBefore, ok := new(big.Int).SetString(auth.ValidBefore, 10)
	if !ok {
		return nil, fmt.Errorf("invalid validBefore %q", auth.ValidBefore)
	}

	nonceHex := auth.Nonce
	if !strings.HasPrefix(strings.ToLower(nonceHex), "0x") {
		nonceHex = "0x" + nonceHex
	}

	nonceBytes, err := hexutil.Decode(nonceHex)
	if err != nil {
		return nil, fmt.Errorf("invalid nonce %q: %w", auth.Nonce, err)
	}
	if len(nonceBytes) != 32 {
		return nil, fmt.Errorf("nonce must be 32 bytes")
	}
	if !common.IsHexAddress(auth.From) {
		return nil, fmt.Errorf("invalid from address: %s", auth.From)
	}
	if !common.IsHexAddress(auth.To) {
		return nil, fmt.Errorf("invalid to address: %s", auth.To)
	}
	if !common.IsHexAddress(requirements.Asset) {
		return nil, fmt.Errorf("invalid asset address: %s", requirements.Asset)
	}

	msg := map[string]interface{}{
		"from":        common.HexToAddress(auth.From).Hex(),
		"to":          common.HexToAddress(auth.To).Hex(),
		"value":       value,
		"validAfter":  validAfter,
		"validBefore": validBefore,
		"nonce":       common.BytesToHash(nonceBytes).Hex(),
	}

	domain := apitypes.TypedDataDomain{
		Name:              name,
		Version:           version,
		ChainId:           gethmath.NewHexOrDecimal256(chainID),
		VerifyingContract: common.HexToAddress(requirements.Asset).Hex(),
	}

	typedData := apitypes.TypedData{
		Types: map[string][]apitypes.Type{
			"EIP712Domain": {
				{Name: "name", Type: "string"},
				{Name: "version", Type: "string"},
				{Name: "chainId", Type: "uint256"},
				{Name: "verifyingContract", Type: "address"},
			},
			"TransferWithAuthorization": {
				{Name: "from", Type: "address"},
				{Name: "to", Type: "address"},
				{Name: "value", Type: "uint256"},
				{Name: "validAfter", Type: "uint256"},
				{Name: "validBefore", Type: "uint256"},
				{Name: "nonce", Type: "bytes32"},
			},
		},
		PrimaryType: "TransferWithAuthorization",
		Domain:      domain,
		Message:     msg,
	}

	return &typedData, nil
}

func randomNonce() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("failed to generate nonce: %w", err)
	}
	return "0x" + hex.EncodeToString(buf), nil
}
