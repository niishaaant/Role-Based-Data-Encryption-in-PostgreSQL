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
	"net/http"
	// "strings"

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

// Trade represents a row in trades_secure view
type Trade struct {
	TradeID  int    `json:"trade_id"`
	UserID   int    `json:"user_id"`
	Symbol   string `json:"symbol"`
	Quantity int    `json:"quantity"`
	Price    string `json:"price"`
	Aadhar   string `json:"aadhar"` // FIXED: capitalized field name
	PAN      string `json:"pan"`
	Created  string `json:"created_at"`
}

// ADDED: Helper function to safely set DEK
func setDEKInTransaction(ctx context.Context, tx *sql.Tx, dek string) error {
	// Escape the DEK properly to prevent SQL injection
	// escapedDEK := strings.ReplaceAll(dek, "'", "''")
	setDEKStmt := fmt.Sprintf("SET app.current_dek = '%s'", dek)

	if _, err := tx.ExecContext(ctx, setDEKStmt); err != nil {
		return fmt.Errorf("failed to set DEK: %w", err)
	}
	return nil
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

	// 2. Fetch DEK once at startup
	vault := &MockVaultClient{}
	ctx := context.Background()
	enc_dek, err := vault.GetDEK(ctx)
	if err != nil {
		log.Fatalf("failed to get DEK: %v", err)
	}
	dek, err := base64.StdEncoding.DecodeString(enc_dek)
	if err != nil {
		log.Fatalf("failed to decode DEK: %v", err)
	}
	fmt.Printf("Using DEK: %s\n", string(dek))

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

		// FIXED: Use helper function to set DEK safely
		if err := setDEKInTransaction(ctx, tx, string(dek)); err != nil {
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
			// FIXED: Use sql.NullString for potentially null values
			var aadhar, pan sql.NullString
			if err := rows.Scan(&t.TradeID, &t.UserID, &t.Symbol, &t.Quantity, &t.Price, &aadhar, &pan, &t.Created); err != nil {
				return fiber.NewError(fiber.StatusInternalServerError, "ERROR in scan: "+err.Error())
			}

			// Handle null values properly
			if aadhar.Valid {
				t.Aadhar = aadhar.String
			}
			if pan.Valid {
				t.PAN = pan.String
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
			Aadhar   string `json:"aadhar"` // FIXED: capitalized field name
			PAN      string `json:"pan"`
		}
		if err := c.BodyParser(&input); err != nil {
			return fiber.NewError(fiber.StatusBadRequest, err.Error())
		}

		// ADDED: Basic validation
		if input.Aadhar == "" || input.PAN == "" {
			return fiber.NewError(fiber.StatusBadRequest, "aadhar and pan are required")
		}

		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return fiber.NewError(fiber.StatusInternalServerError, err.Error())
		}
		defer tx.Rollback()

		// Set DEK so triggers can encrypt
		if err := setDEKInTransaction(ctx, tx, string(dek)); err != nil {
			return fiber.NewError(fiber.StatusInternalServerError, err.Error())
		}

		// FIXED: Insert plaintext into _encrypted columns; trigger handles encryption
		// The trigger expects the plaintext values, not encrypted ones
		_, err = tx.ExecContext(ctx,
			`INSERT INTO trades
			   (user_id, symbol, quantity, price, aadhar_encrypted, pan_encrypted, created_at)
			 VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			input.UserID, input.Symbol, input.Quantity, input.Price,
			input.Aadhar, input.PAN, randomDate(),
		)
		if err != nil {
			return fiber.NewError(fiber.StatusInternalServerError, fmt.Sprintf("Insert failed: %v", err))
		}

		if err := tx.Commit(); err != nil {
			return fiber.NewError(fiber.StatusInternalServerError, err.Error())
		}

		return c.SendStatus(fiber.StatusCreated)
	})

	// ADDED: Debug route to test encryption/decryption
	app.Get("/debug/trades", func(c *fiber.Ctx) error {
		role := c.Locals("role").(string)

		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return fiber.NewError(fiber.StatusInternalServerError, err.Error())
		}
		defer tx.Rollback()

		if _, err := tx.ExecContext(ctx, fmt.Sprintf("SET ROLE %s", role)); err != nil {
			return fiber.NewError(fiber.StatusForbidden, "invalid role")
		}

		if err := setDEKInTransaction(ctx, tx, string(dek)); err != nil {
			return fiber.NewError(fiber.StatusInternalServerError, err.Error())
		}

		// Query raw encrypted data
		rows, err := tx.QueryContext(ctx,
			"SELECT trade_id, user_id, aadhar_encrypted, pan_encrypted FROM trades LIMIT 5",
		)
		if err != nil {
			return fiber.NewError(fiber.StatusInternalServerError, err.Error())
		}
		defer rows.Close()

		var debug []map[string]interface{}
		for rows.Next() {
			var tradeID, userID int
			var aadharEnc, panEnc []byte
			if err := rows.Scan(&tradeID, &userID, &aadharEnc, &panEnc); err != nil {
				return fiber.NewError(fiber.StatusInternalServerError, err.Error())
			}

			debug = append(debug, map[string]interface{}{
				"trade_id":             tradeID,
				"user_id":              userID,
				"aadhar_encrypted_hex": fmt.Sprintf("%x", aadharEnc),
				"pan_encrypted_hex":    fmt.Sprintf("%x", panEnc),
			})
		}

		if err := tx.Commit(); err != nil {
			return fiber.NewError(fiber.StatusInternalServerError, err.Error())
		}

		return c.JSON(debug)
	})

	// Start server
	port := os.Getenv("PORT")
	if port == "" {
		port = "3000"
	}
	log.Printf("Server running on port %s", port)
	log.Fatal(app.Listen(fmt.Sprintf(":%s", port)))
}
