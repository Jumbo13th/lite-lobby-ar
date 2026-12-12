// Command ll-verify answers the game servers' player checks on 127.0.0.1 and forwards them,
// signed, to the website. One process serves every game server on the host.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	stdlog "log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Jumbo13th/lite-lobby-ar/uplink/internal/verify"
)

var version = "dev"

const (
	headerTimeout  = 2 * time.Second
	maxHeaderBytes = 4096
	writeSlack     = 5 * time.Second
	connsPerPort   = 32
)

func main() {
	configPath := flag.String("config", "", "path to the configuration file")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	if *configPath == "" {
		log.Error("-config is required")
		os.Exit(2)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, *configPath, verify.Transport(), log); err != nil {
		log.Error("stopped", "error", err)
		os.Exit(1)
	}
}

// run takes the transport as a parameter, so tests trust their own website's certificate
// without a setting that a host could turn on.
func run(ctx context.Context, configPath string, transport http.RoundTripper, log *slog.Logger) error {
	cfg, err := verify.Load(configPath)
	if err != nil {
		return err
	}
	var ports []string
	var portNumbers []int
	longest := 0
	for _, sc := range cfg.Servers {
		ports = append(ports, strconv.Itoa(sc.Port))
		portNumbers = append(portNumbers, sc.Port)
		longest = max(longest, sc.DeadlineSeconds)
	}
	listeners, err := verify.Listen(portNumbers)
	if err != nil {
		return err
	}
	mem, damaged, err := verify.LoadMemory(cfg.StateDir, time.Now)
	if err != nil {
		closeAll(listeners)
		return err
	}
	if damaged != "" {
		log.Warn("memory file damaged, set aside", "file", damaged)
	}
	up := verify.NewUpstream(cfg.Website, transport, time.Now)
	var vs []*verify.Server
	for _, sc := range cfg.Servers {
		vs = append(vs, verify.NewServer(cfg, sc, up, mem, version, log))
	}
	if err := verify.RestoreCounts(cfg.StateDir, vs); err != nil {
		closeAll(listeners)
		return err
	}

	ctx, fail := context.WithCancelCause(ctx)
	defer fail(nil)
	loops, stopLoops := context.WithCancel(context.Background())
	defer stopLoops()
	var wg, serving, open sync.WaitGroup
	var servers []*http.Server
	var limited []net.Listener
	for i, sc := range cfg.Servers {
		s := vs[i]
		longestAnswer := time.Duration(sc.DeadlineSeconds)*time.Second + writeSlack
		hs := &http.Server{
			Handler:           s,
			ReadHeaderTimeout: headerTimeout,
			// net/http drains a declared body the handler refused and sets no read deadline
			// for it, so a client that never sends the body would hold one of the port's
			// connections. A read deadline passing mid-check cancels only the request's
			// context, which checks do not use, so it can equal WriteTimeout.
			ReadTimeout:    longestAnswer,
			MaxHeaderBytes: maxHeaderBytes,
			WriteTimeout:   longestAnswer,
			ErrorLog:       stdlog.New(io.Discard, "", 0),
			ConnState: func(_ net.Conn, st http.ConnState) {
				switch st {
				case http.StateNew:
					open.Add(1)
				case http.StateClosed, http.StateHijacked:
					open.Done()
				}
			},
		}
		hs.SetKeepAlivesEnabled(false)
		servers = append(servers, hs)
		l := verify.LimitConnections(listeners[sc.Port], connsPerPort)
		limited = append(limited, l)
		serving.Go(func() {
			if err := hs.Serve(l); ctx.Err() == nil {
				fail(fmt.Errorf("port %d: %w", sc.Port, err))
			}
		})
		wg.Go(func() { s.Run(loops) })
	}
	wg.Go(func() { mem.Run(loops, log) })
	log.Info("started", "version", version, "servers", len(cfg.Servers), "ports", strings.Join(ports, ","))

	<-ctx.Done()
	drain(limited, &serving, &open, time.Duration(longest)*time.Second+writeSlack)
	for _, hs := range servers {
		hs.Close()
	}
	stopLoops()
	wg.Wait()
	err = errors.Join(verify.SaveCounts(cfg.StateDir, vs), mem.Flush())
	if cause := context.Cause(ctx); !errors.Is(cause, context.Canceled) {
		return errors.Join(cause, err)
	}
	return err
}

func closeAll(listeners map[int]net.Listener) {
	for _, l := range listeners {
		l.Close()
	}
}

// drain never calls Shutdown, which drops a request read after it began: it stops accepting,
// leaving queued connections on the socket systemd holds, and lets accepted ones finish.
func drain(listeners []net.Listener, serving, open *sync.WaitGroup, limit time.Duration) {
	for _, l := range listeners {
		l.Close()
	}
	serving.Wait()
	done := make(chan struct{})
	go func() {
		open.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(limit):
	}
}
