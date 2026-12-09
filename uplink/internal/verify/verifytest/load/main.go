// Command load sends player checks with random identities at a fixed rate and prints the
// answers by status and latency percentiles, to measure the program's footprint on a test host.
package main

import (
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sync"
	"time"
)

const maxOutstanding = 4096

func main() {
	target := flag.String("url", "http://127.0.0.1:18101/api/gameserver/player", "the program's player check address")
	secret := flag.String("secret", "", "the local secret to send")
	rate := flag.Int("rate", 1000, "requests per second")
	duration := flag.Duration("duration", 60*time.Second, "how long to send")
	flag.Parse()
	if *rate < 1 || *duration <= 0 {
		fmt.Fprintln(os.Stderr, "-rate and -duration must be positive")
		os.Exit(2)
	}

	client := &http.Client{Timeout: 35 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	var mu sync.Mutex
	statuses := map[string]int{}
	var latencies []time.Duration
	slots := make(chan struct{}, maxOutstanding)
	var wg sync.WaitGroup

	interval := time.Second / time.Duration(*rate)
	start := time.Now()
	for i := 0; ; i++ {
		next := start.Add(time.Duration(i) * interval)
		if next.Sub(start) >= *duration {
			break
		}
		time.Sleep(time.Until(next))
		select {
		case slots <- struct{}{}:
		default:
			mu.Lock()
			statuses["skipped"]++
			mu.Unlock()
			continue
		}
		wg.Go(func() {
			defer func() { <-slots }()
			q := url.Values{"arma_id": {identity()}, "secret": {*secret}}
			began := time.Now()
			status := "error"
			if resp, err := client.Get(*target + "?" + q.Encode()); err == nil {
				io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				status = fmt.Sprint(resp.StatusCode)
			}
			took := time.Since(began)
			mu.Lock()
			statuses[status]++
			latencies = append(latencies, took)
			mu.Unlock()
		})
	}
	wg.Wait()

	keys := make([]string, 0, len(statuses))
	for k := range statuses {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		fmt.Printf("%-8s %d\n", k, statuses[k])
	}
	if len(latencies) == 0 {
		return
	}
	slices.Sort(latencies)
	at := func(p float64) time.Duration { return latencies[int(p*float64(len(latencies)-1))] }
	fmt.Printf("latency  p50 %v  p90 %v  p99 %v  max %v\n", at(0.50), at(0.90), at(0.99), latencies[len(latencies)-1])
}

func identity() string {
	return fmt.Sprintf("%08x-%04x-4%03x-8%03x-%012x", rand.Uint32(), rand.Uint32()&0xffff, rand.Uint32()&0xfff, rand.Uint32()&0xfff, rand.Uint64()&0xffffffffffff)
}
