package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"os"
	"testing"
	"time"
)

// Trade represents the structure of the data for a trade.
// This needs to match the expected JSON format of your APIs.
type Trade struct {
	UserID   int    `json:"user_id"`
	Symbol   string `json:"symbol"`
	Quantity int    `json:"quantity"`
	Price    string `json:"price"`
	Aadhar   string `json:"aadhar"`
	PAN      string `json:"pan"`
}

var (
	// Base URLs for the two APIs. These are read from environment variables.
	// Default to localhost ports if the variables are not set.
	secureAPIURL = getEnv("SECURE_API_URL", "http://localhost:3000")
	plainAPIURL  = getEnv("PLAIN_API_URL", "http://localhost:3001")

	// Create a single, reusable HTTP client to improve performance.
	client = &http.Client{
		Timeout: 10 * time.Second,
	}
)

// getEnv is a helper function to read an environment variable or return a default value.
func getEnv(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok {
		return value
	}
	return fallback
}

// generateRandomTrade creates a new Trade object with random data for benchmarking inserts.
func generateRandomTrade() Trade {
	return Trade{
		UserID:   rand.Intn(1000) + 1,
		Symbol:   fmt.Sprintf("SYM%d", rand.Intn(100)),
		Quantity: rand.Intn(100) + 1,
		Price:    fmt.Sprintf("%.2f", rand.Float64()*200),
		Aadhar:   fmt.Sprintf("%012d", rand.Int63n(1000000000000)),
		PAN:      fmt.Sprintf("ABCDE%04dF", rand.Intn(10000)),
	}
}

// --- Benchmark Functions for the Secure API (oldMain.go) ---

// BenchmarkSecureInsert measures the performance of POST /trades on the secure API.
func BenchmarkSecureInsert(b *testing.B) {
	// The endpoint for creating a trade.
	url := secureAPIURL + "/trades"

	// Run the benchmark b.N times. b.N is adjusted by the testing framework.
	b.ResetTimer() // Start the timer after setup.
	for i := 0; i < b.N; i++ {
		// Generate a new trade for each request to avoid caching effects.
		trade := generateRandomTrade()
		payload, err := json.Marshal(trade)
		if err != nil {
			b.Fatalf("Failed to marshal trade JSON: %v", err)
		}

		// Create the HTTP request.
		req, err := http.NewRequest("POST", url, bytes.NewBuffer(payload))
		if err != nil {
			b.Fatalf("Failed to create request: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		// Set headers required by the API's middleware.
		req.Header.Set("X-Role", "admin_role")
		req.Header.Set("X-User-ID", fmt.Sprintf("%d", trade.UserID))

		// Execute the request.
		resp, err := client.Do(req)
		if err != nil {
			b.Fatalf("Request failed: %v", err)
		}

		// It's important to close the response body to free up resources.
		resp.Body.Close()

		// Check for the expected status code.
		if resp.StatusCode != http.StatusCreated {
			b.Fatalf("Expected status 201 Created, but got %d", resp.StatusCode)
		}
	}
}

// BenchmarkSecureSelect measures the performance of GET /trades on the secure API.
func BenchmarkSecureSelect(b *testing.B) {
	// The endpoint for fetching trades.
	url := secureAPIURL + "/trades"
	// The user ID we are querying for.
	const userIDForQuery = "1"

	// Run the benchmark b.N times.
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		// Create the HTTP request.
		req, err := http.NewRequest("GET", url, nil)
		if err != nil {
			b.Fatalf("Failed to create request: %v", err)
		}
		// Set headers required by the API's middleware.
		req.Header.Set("X-Role", "admin_role")
		req.Header.Set("X-User-ID", userIDForQuery)

		// Execute the request.
		resp, err := client.Do(req)
		if err != nil {
			b.Fatalf("Request failed: %v", err)
		}
		resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			b.Fatalf("Expected status 200 OK, but got %d", resp.StatusCode)
		}
	}
}

// --- Benchmark Functions for the Plain API (plainDbApi.go) ---

// BenchmarkPlainInsert measures the performance of POST /trades on the plain API.
func BenchmarkPlainInsert(b *testing.B) {
	url := plainAPIURL + "/trades"

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		trade := generateRandomTrade()
		payload, err := json.Marshal(trade)
		if err != nil {
			b.Fatalf("Failed to marshal trade JSON: %v", err)
		}

		req, err := http.NewRequest("POST", url, bytes.NewBuffer(payload))
		if err != nil {
			b.Fatalf("Failed to create request: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Role", "admin_role")
		req.Header.Set("X-User-ID", fmt.Sprintf("%d", trade.UserID))

		resp, err := client.Do(req)
		if err != nil {
			b.Fatalf("Request failed: %v", err)
		}
		resp.Body.Close()

		if resp.StatusCode != http.StatusCreated {
			b.Fatalf("Expected status 201 Created, but got %d", resp.StatusCode)
		}
	}
}

// BenchmarkPlainSelect measures the performance of GET /trades on the plain API.
func BenchmarkPlainSelect(b *testing.B) {
	url := plainAPIURL + "/trades"
	const userIDForQuery = "1"

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req, err := http.NewRequest("GET", url, nil)
		if err != nil {
			b.Fatalf("Failed to create request: %v", err)
		}
		req.Header.Set("X-Role", "admin_role")
		req.Header.Set("X-User-ID", userIDForQuery)

		resp, err := client.Do(req)
		if err != nil {
			b.Fatalf("Request failed: %v", err)
		}
		resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			b.Fatalf("Expected status 200 OK, but got %d", resp.StatusCode)
		}
	}
}
