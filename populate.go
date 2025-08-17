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

	_ "github.com/lib/pq"
)

var (
	symbols = []string{"INFY", "TCS", "RELIANCE", "HDFC", "ITC", "WIPRO", "BAJAJ", "AXIS", "ONGC", "ADANI"}
	pans    = []string{"ABCDE1234F", "PQRSX5678K", "LMNOP9876T", "QWERT1234L", "ZXCVB5678P"}
	aadhars    = []string{"123-45-6789", "987-65-4321", "111-22-3333", "444-55-6666", "777-88-9999"}
)

func randomDate() string {
	// Return a random time within the past 90 days
	now := time.Now()
	past := now.AddDate(0, 0, -rand.Intn(90))
	return past.Format(time.RFC3339)
}

// VaultClient defines how we fetch the DEK from our secure vault.
type VaultClient interface {
	GetDEK(ctx context.Context) (string, error)
}

// MockVaultClient is a stubbed implementation for testing.
type MockVaultClient struct {}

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


func main() {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL must be set")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		log.Fatalf("Failed to connect: %v", err)
	}
	defer db.Close()

	// 2. Fetch DEK once at startup
	vault := &MockVaultClient{}
	ctx := context.Background()
	base64DEK, err := vault.GetDEK(ctx)
	if err != nil {
		log.Fatalf("failed to get DEK: %v", err)
	}
	dek, _ := base64.StdEncoding.DecodeString(base64DEK)
	// ctx := context.Background()
	rand.Seed(time.Now().UnixNano())

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		log.Fatalf("BeginTx error: %v", err)
	}
	defer tx.Rollback()

	// Directly interpolate the value into the SET statement (safe here since base64DEK is controlled)
	setDEKStmt := fmt.Sprintf("SET app.current_dek = '%s'", string(dek))
	_, err = tx.ExecContext(ctx, setDEKStmt)
	if err != nil {
		log.Fatalf("SET app.current_dek failed: %v", err)
	}

	for i := 0; i < 100000; i++ {
		userID := rand.Intn(5000) + 1
		symbol := symbols[rand.Intn(len(symbols))]
		quantity := rand.Intn(100) + 1
		price := fmt.Sprintf("%.2f", rand.Float64()*3000+500)
		aadhar := aadhars[rand.Intn(len(aadhars))]
		pan := pans[rand.Intn(len(pans))]

		_, err := tx.ExecContext(ctx, `
			INSERT INTO trades (user_id, symbol, quantity, price, aadhar_encrypted, pan_encrypted, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			userID, symbol, quantity, price, aadhar, pan, randomDate(),
		)
		if err != nil {
			log.Fatalf("Insert failed at row %d: %v", i+1, err)
		}
	}

	if err := tx.Commit(); err != nil {
		log.Fatalf("Commit failed: %v", err)
	}

	fmt.Println("✅ Successfully inserted 100 dummy trades.")
}
