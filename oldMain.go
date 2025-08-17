package main

import (
	"context"
	"database/sql"
	"encoding/base64"
	"fmt"
	"log"
	"math/rand"
	"os"
	"time"
	"encoding/json"
	"net/http"
	"io"

	"github.com/gofiber/fiber/v2"
	_ "github.com/lib/pq"
)

// VaultClient defines how we fetch the DEK from our secure vault.
type VaultClient interface {
	GetDEK(ctx context.Context) (string, error)
}

func randomDate() string {
	// Return a random time within the past 90 days
	now := time.Now()
	past := now.AddDate(0, 0, -rand.Intn(90))
	return past.Format(time.RFC3339)
}

// MockVaultClient is a stubbed implementation for testing.
type MockVaultClient struct{}

func (m *MockVaultClient) GetDEK(ctx context.Context) (string, error) {
	// In production, integrate with AWS KMS, HashiCorp Vault, etc.
	// Here, we read a base64 DEK from an env var for simplicity.
	dek := os.Getenv("BASE64_DEK")
	if dek == "" {
		return "", fmt.Errorf("BASE64_DEK empty")
	}
	// validate base64
	if _, err := base64.StdEncoding.DecodeString(dek); err != nil {
		return "", fmt.Errorf("invalid base64 DEK: %w", err)
	}
	return dek, nil
}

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


// Trade represents a row in trades_secure view
type Trade struct {
	TradeID  int    `json:"trade_id"`
	UserID   int    `json:"user_id"`
	Symbol   string `json:"symbol"`
	Quantity int    `json:"quantity"`
	Price    string `json:"price"`
	Aadhar   string `json:"aadhar"`
	PAN      string `json:"pan"`
	Created  string `json:"created_at"`
}

func main() {
	// 1. Setup DB
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL must be set, e.g.: postgres://user:pass@host:5432/dbname?sslmode=require")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		log.Fatalf("db.Open error: %v", err)
	}
	defer db.Close()

	// ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	// defer cancel()

	// 2. Fetch DEK once at startup
	vault, _ := NewVaultClient()
	ctx := context.Background()
	enc_dek, err := vault.GetDEK(ctx)
	if err != nil {
		log.Fatalf("failed to get DEK: %v", err)
	}
	dek, _ := base64.StdEncoding.DecodeString(enc_dek)
	fmt.Printf("Using DEK: %s\n", dek)

	// 3. Start Fiber
	app := fiber.New()

	// Middleware: extract role & userID
	app.Use(func(c *fiber.Ctx) error {
		// For testing, use headers X-Role and X-User-ID
		role := c.Get("X-Role")
		if role == "" {
			return fiber.NewError(fiber.StatusUnauthorized, "missing X-Role header")
		}
		c.Locals("role", role)

		userID := c.Get("X-User-ID")
		if userID == "" {
			return fiber.NewError(fiber.StatusUnauthorized, "missing X-User-ID header")
		}
		c.Locals("userID", userID)
		return c.Next()
	})

	// Route: GET /trades
	app.Get("/trades", func(c *fiber.Ctx) error {
		role := c.Locals("role").(string)
		userID := c.Locals("userID").(string)

		// Start tx
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return fiber.NewError(fiber.StatusInternalServerError, err.Error())
		}
		defer tx.Rollback()

		// Set ROLE & DEK
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("SET ROLE %s", role)); err != nil {
			return fiber.NewError(fiber.StatusForbidden, "invalid role")
		}
		setDEKStmt := fmt.Sprintf("SET app.current_dek = '%s'", string(dek))
		fmt.Printf("Setting DEK: %s\n", setDEKStmt)
		if _, err := tx.ExecContext(ctx, setDEKStmt); err != nil {
			return fiber.NewError(fiber.StatusInternalServerError, err.Error())
		}

		// Query secure view
		rows, err := tx.QueryContext(ctx,
			"SELECT trade_id, user_id, symbol, quantity, price, aadhar, pan, created_at FROM trades_secure WHERE user_id = $1",
			userID,
		)
		if err != nil {
			return fiber.NewError(fiber.StatusInternalServerError, err.Error())
		}
		defer rows.Close()

		var trades []Trade
		for rows.Next() {
			var t Trade
			if err := rows.Scan(&t.TradeID, &t.UserID, &t.Symbol, &t.Quantity, &t.Price, &t.Aadhar, &t.PAN, &t.Created); err != nil {
				return fiber.NewError(fiber.StatusInternalServerError, "ERROR in scan: "+err.Error())
			}
			trades = append(trades, t)
		}

		if err := tx.Commit(); err != nil {
			return fiber.NewError(fiber.StatusInternalServerError, err.Error())
		}

		return c.JSON(trades)
	})

	// Route: POST /trades
	// Expects JSON {user_id, symbol, quantity, price, aadhar, pan}
	app.Post("/trades", func(c *fiber.Ctx) error {
		var input struct {
			UserID   int    `json:"user_id"`
			Symbol   string `json:"symbol"`
			Quantity int    `json:"quantity"`
			Price    string `json:"price"`
			Aadhar   string `json:"aadhar"`
			PAN      string `json:"pan"`
			// Created  string `json:"created_at"`
		}
		if err := c.BodyParser(&input); err != nil {
			return fiber.NewError(fiber.StatusBadRequest, err.Error())
		}

		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return fiber.NewError(fiber.StatusInternalServerError, err.Error())
		}
		defer tx.Rollback()

		// No need to SET ROLE for inserts if your DB user is already limited,
		// but if needed, you can mimic the GET route pattern.
		// Also set DEK so triggers can encrypt.
		setDEKStmt := fmt.Sprintf("SET app.current_dek = '%s'", string(dek))
		fmt.Printf("Setting DEK for insert: %s\n", setDEKStmt)
		if _, err := tx.ExecContext(ctx, setDEKStmt); err != nil {
			return fiber.NewError(fiber.StatusInternalServerError, err.Error())
		}

		// Insert plaintext into _encrypted columns; trigger handles encryption
		_, err = tx.ExecContext(ctx,
			`INSERT INTO trades
			   (user_id, symbol, quantity, price, aadhar_encrypted, pan_encrypted, created_at)
			 VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			input.UserID, input.Symbol, input.Quantity, input.Price, input.Aadhar, input.PAN, randomDate(),
		)
		if err != nil {
			return fiber.NewError(fiber.StatusInternalServerError, err.Error())
		}

		if err := tx.Commit(); err != nil {
			return fiber.NewError(fiber.StatusInternalServerError, err.Error())
		}

		return c.SendStatus(fiber.StatusCreated)
	})

	// Start server
	port := os.Getenv("PORT")
	if port == "" {
		port = "3000"
	}
	log.Printf("Server running on port %s", port)
	log.Fatal(app.Listen(fmt.Sprintf(":%s", port)))
}
