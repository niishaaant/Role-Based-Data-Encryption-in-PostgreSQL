package main

import (
	"context"
	"database/sql"
	// "fmt"
	"log"
	"os"
	"time"
	"math/rand"

	"github.com/gofiber/fiber/v2"
	_ "github.com/lib/pq"
)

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

func randomDate() string {
	now := time.Now()
	past := now.AddDate(0, 0, -rand.Intn(90))
	return past.Format(time.RFC3339)
}

func main() {
	dsn := os.Getenv("DATABASE_URL_PLAIN")
	if dsn == "" {
		log.Fatal("DATABASE_URL_PLAIN must be set")
	}

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		log.Fatalf("failed to connect to DB: %v", err)
	}
	defer db.Close()

	app := fiber.New()

	// Middleware to require X-User-ID and X-Role
	app.Use(func(c *fiber.Ctx) error {
		role := c.Get("X-Role")
		if role == "" {
			return fiber.NewError(fiber.StatusUnauthorized, "Missing X-Role header")
		}
		c.Locals("role", role)

		userID := c.Get("X-User-ID")
		if userID == "" {
			return fiber.NewError(fiber.StatusUnauthorized, "Missing X-User-ID header")
		}
		c.Locals("userID", userID)

		return c.Next()
	})

	// GET /trades
	app.Get("/trades", func(c *fiber.Ctx) error {
		userID := c.Locals("userID").(string)

		rows, err := db.QueryContext(context.Background(),
			`SELECT trade_id, user_id, symbol, quantity, price, aadhar, pan, created_at
			 FROM trades WHERE user_id = $1`, userID,
		)
		if err != nil {
			return fiber.NewError(fiber.StatusInternalServerError, err.Error())
		}
		defer rows.Close()

		var trades []Trade
		for rows.Next() {
			var t Trade
			if err := rows.Scan(&t.TradeID, &t.UserID, &t.Symbol, &t.Quantity, &t.Price, &t.Aadhar, &t.PAN, &t.Created); err != nil {
				return fiber.NewError(fiber.StatusInternalServerError, err.Error())
			}
			trades = append(trades, t)
		}
		return c.JSON(trades)
	})

	// POST /trades
	app.Post("/trades", func(c *fiber.Ctx) error {
		var input struct {
			UserID   int    `json:"user_id"`
			Symbol   string `json:"symbol"`
			Quantity int    `json:"quantity"`
			Price    string `json:"price"`
			Aadhar   string `json:"aadhar"`
			PAN      string `json:"pan"`
		}
		if err := c.BodyParser(&input); err != nil {
			return fiber.NewError(fiber.StatusBadRequest, err.Error())
		}

		_, err := db.ExecContext(context.Background(),
			`INSERT INTO trades (user_id, symbol, quantity, price, aadhar, pan, created_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			input.UserID, input.Symbol, input.Quantity, input.Price, input.Aadhar, input.PAN, randomDate(),
		)
		if err != nil {
			return fiber.NewError(fiber.StatusInternalServerError, err.Error())
		}

		return c.SendStatus(fiber.StatusCreated)
	})

	// Start server
	port := os.Getenv("PORT_PLAIN")
	if port == "" {
		port = "3001" // default to 3001 for plain API
	}
	log.Printf("Plain DB API running on port %s", port)
	log.Fatal(app.Listen(":" + port))
}
