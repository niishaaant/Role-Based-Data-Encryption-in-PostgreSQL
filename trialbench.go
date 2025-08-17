package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"sync"
	"time"
)

const (
	totalRequests = 10000
	concurrency   = 100
	apiURL        = "http://localhost:3001/trades"
	userID        = "123"
	role          = "admin_role"
)

var (
	times []time.Duration
	mu    sync.Mutex
)

func main() {
	start := time.Now()

	var wg sync.WaitGroup
	jobs := make(chan int, totalRequests)

	// Start worker pool
	for w := 0; w < concurrency; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range jobs {
				measureGetLatency()
			}
		}()
	}

	// Send jobs
	for i := 0; i < totalRequests; i++ {
		jobs <- i
	}
	close(jobs)

	wg.Wait()

	// Calculate latency statistics
	var total time.Duration
	var min = time.Hour
	var max time.Duration

	for _, d := range times {
		total += d
		if d < min {
			min = d
		}
		if d > max {
			max = d
		}
	}
	avg := total / time.Duration(len(times))

	fmt.Printf("\n📊 Benchmark Results (GET /trades)\n")
	fmt.Printf("Total requests: %d\n", totalRequests)
	fmt.Printf("Concurrency: %d\n", concurrency)
	fmt.Printf("Elapsed time: %v\n", time.Since(start))
	fmt.Printf("Average latency: %v\n", avg)
	fmt.Printf("Minimum latency: %v\n", min)
	fmt.Printf("Maximum latency: %v\n", max)
}

func measureGetLatency() {
	req, err := http.NewRequest("GET", apiURL, nil)
	if err != nil {
		log.Printf("Request creation failed: %v", err)
		return
	}

	req.Header.Set("X-User-ID", userID)
	req.Header.Set("X-Role", role)

	start := time.Now()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Printf("Request failed: %v", err)
		return
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()

	duration := time.Since(start)

	mu.Lock()
	times = append(times, duration)
	mu.Unlock()
}
