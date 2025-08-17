package main

import (
	"context"
	"database/sql"
	// "fmt"
	"log"
	"math/rand"
	"os"
	"time"

	_ "github.com/lib/pq"
)

const totalRows = 100000

var symbols = []string{"AAPL", "GOOG", "TSLA", "MSFT", "AMZN", "RELIANCE", "TCS"}

func randomString(length int) string {
	chars := []rune("ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789")
	s := make([]rune, length)
	for i := range s {
		s[i] = chars[rand.Intn(len(chars))]
	}
	return string(s)
}

func randomDate() time.Time {
	now := time.Now()
	return now.AddDate(0, 0, -rand.Intn(180)) // Past 180 days
}

func main() {
	rand.Seed(time.Now().UnixNano())

	dsn := os.Getenv("DATABASE_URL_PLAIN")
	if dsn == "" {
		log.Fatal("DATABASE_URL_PLAIN must be set")
	}

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		log.Fatalf("DB open error: %v", err)
	}
	defer db.Close()

	log.Printf("Inserting %d rows into plain trades table...\n", totalRows)

	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		log.Fatal("Transaction start failed:", err)
	}

	stmt, err := tx.Prepare(`
		INSERT INTO trades (user_id, symbol, quantity, price, aadhar, pan, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`)
	if err != nil {
		log.Fatal("Prepare failed:", err)
	}
	defer stmt.Close()

	for i := 0; i < totalRows; i++ {
		userID := rand.Intn(5000) + 1
		symbol := symbols[rand.Intn(len(symbols))]
		quantity := rand.Intn(500) + 1
		price := float64(rand.Intn(100000)) / 100.0
		aadhar := randomString(12)
		pan := randomString(10)
		created := randomDate()

		_, err := stmt.Exec(userID, symbol, quantity, price, aadhar, pan, created)
		if err != nil {
			log.Fatalf("Insert failed at row %d: %v", i, err)
		}

		if i > 0 && i%10000 == 0 {
			log.Printf("Inserted %d rows...", i)
		}
	}

	if err := tx.Commit(); err != nil {
		log.Fatal("Commit failed:", err)
	}

	log.Println("✅ Done inserting 100,000 rows.")
}
