package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"time"
)

// VaultClient implements the interface to fetch a DEK from Vault
type RealVaultClient struct {
	BaseURL string
	Token   string
	KeyPath string // e.g., "/cubbyhole/key"
}

// NewVaultClient initializes a new RealVaultClient
func NewVaultClient() (*RealVaultClient, error) {
	baseURL := os.Getenv("VAULT_ADDR")     // e.g., http://localhost:8200
	token := os.Getenv("VAULT_TOKEN")      // your Vault token
	keyPath := os.Getenv("VAULT_KEY_PATH") // e.g., /cubbyhole/key
	if baseURL == "" || token == "" {
		return nil, fmt.Errorf("VAULT_ADDR or VAULT_TOKEN not set")
	}
	return &RealVaultClient{BaseURL: baseURL, Token: token, KeyPath: keyPath}, nil
}

// GetDEK fetches the base64 DEK from Vault's cubbyhole
func (v *RealVaultClient) GetDEK(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.BaseURL+v.KeyPath, nil)
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("X-Vault-Token", v.Token)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to contact Vault: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("non-200 from Vault: %s - %s", resp.Status, string(bodyBytes))
	}

	var vaultResp struct {
		Data struct {
			DEK string `json:"DEK"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&vaultResp); err != nil {
		return "", fmt.Errorf("failed to decode response: %w", err)
	}

	// Validate base64
	if _, err := base64.StdEncoding.DecodeString(vaultResp.Data.DEK); err != nil {
		return "", fmt.Errorf("invalid base64 DEK from vault: %w", err)
	}

	return vaultResp.Data.DEK, nil
}

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	vaultClient, err := NewVaultClient()
	if err != nil {
		log.Fatalf("failed to init vault client: %v", err)
	}

	dek, err := vaultClient.GetDEK(ctx)
	if err != nil {
		log.Fatalf("failed to fetch DEK from vault: %v", err)
	}
	fmt.Println("Fetched DEK:", dek)
}
