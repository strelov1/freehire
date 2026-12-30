// Command search-rollout runs a blue-green SearchDB upgrade: the gateway that is
// the only path to both engines, and the coordinator that checks, prepares and
// hands over. See docs/agents/workers/searchdb.md#blue-green-engine-upgrade.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/observability"
	"github.com/strelov1/freehire/internal/search/rollout"
)

const usage = `usage: search-rollout <command> [flags]

  gateway   serve HTTP and native traffic for the releases in the manifest
  check     compare two releases without changing anything
  init      record the current writer
  prepare   register a standby and start capturing its changes
  status    print the rollout state
  share N   send N% of reads to the standby (0 shadows only; 1, 10, 50, 100)
  promote   move writes and queues to the standby
  rollback  move them back to the previous writer
  abort     cancel an interrupted handoff
  finish    retire the standby
  detach    lift the writer's fence before removing the gateway

DATABASE_URL names the source database. -manifest lists the releases`

func main() { os.Exit(runMain(os.Args[1:])) }

// runMain reports failures the way cmd/server does. This is a daemon and an
// operator CLI, not a fleet worker: worker.Main skips a paused run and exits 0,
// which would drop a rollback and report it done.
func runMain(args []string) int {
	shutdown, err := observability.InitLogs("freehire-search-rollout")
	if err != nil {
		log.Printf("search-rollout: exception reporting: %v", err)
		return 1
	}
	defer shutdown()
	defer func() {
		if value := recover(); value != nil {
			observability.CapturePanic(context.Background(), value)
			panic(value)
		}
	}()
	err = run(args)
	if err == nil {
		return 0
	}
	var mistake usageError
	if !errors.As(err, &mistake) {
		observability.CaptureError(context.Background(), err)
	}
	log.Printf("search-rollout: %v", err)
	return 1
}

// usageError is a mistake in the command line itself: the operator reads it, and
// it is not reported as an exception.
type usageError struct{ error }

func run(args []string) error {
	if len(args) == 0 {
		return usageError{errors.New(usage)}
	}
	command, args := args[0], args[1:]
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	manifestPath := flags.String("manifest", os.Getenv("FREEHIRE_SEARCHDB_MANIFEST"), "release manifest (JSON)")
	heartbeat := flags.Duration("heartbeat", 10*time.Second, "standby silence that makes it unfit")
	var share int
	var (
		httpAddr, nativeAddr *string
		options              gatewayOptions
		every, maxExclude    *int
		from, to, writer     *string
		candidate            *string
		expected             *int64
		timeout              *time.Duration
		maxRepairs           int
		maxQueued            int
		limits               thresholds
	)
	gates := func() {
		flags.Int64Var(&limits.minRequests, "min-requests", 1000, "candidate requests a step needs")
		flags.Int64Var(&limits.minAligned, "min-aligned", 100, "comparisons on unchanged data a step needs")
		flags.DurationVar(&limits.minDwell, "min-dwell", 15*time.Minute, "time a step needs")
		flags.Float64Var(&limits.ratio, "max-latency-ratio", 1.2, "candidate p95 and p99 over the writer's")
		flags.DurationVar(&limits.maxP99, "max-p99", time.Second, "candidate p99 budget")
		flags.Float64Var(&limits.maxMismatch, "max-mismatch-rate", 0, "share of comparisons that may differ, as the gateway tolerates")
	}
	switch command {
	case "gateway":
		httpAddr = flags.String("http", "127.0.0.1:17900", "HTTP listener")
		nativeAddr = flags.String("native", "127.0.0.1:17901", "native listener")
		flags.DurationVar(&options.maxLag, "max-lag", 30*time.Second, "oldest unapplied change a serving standby may have")
		flags.DurationVar(&options.refresh, "refresh", 200*time.Millisecond, "rollout state poll interval")
		every = flags.Int("shadow-every", 10, "compare one in N served reads")
		flags.DurationVar(&options.attempt, "attempt-timeout", 3*time.Second, "one read attempt while the other release could answer")
		flags.Float64Var(&options.maxMismatch, "max-mismatch-rate", 0, "share of comparisons that may differ before withdrawal")
		maxExclude = flags.Int("max-exclude", 5000, "pending removals a standby read may exclude")
	case "check":
		from, to = flags.String("from", "", "serving release"), flags.String("to", "", "new release")
	case "init":
		writer = flags.String("writer", "", "release that writes now")
	case "prepare":
		candidate = flags.String("candidate", "", "standby release")
	case "share":
		if len(args) == 0 {
			return usageError{errors.New("share needs a percentage")}
		}
		n, err := strconv.Atoi(args[0])
		if err != nil {
			return usageError{fmt.Errorf("share: %w", err)}
		}
		share, args = n, args[1:]
		gates()
	case "promote", "rollback":
		to = flags.String("to", "", "release to hand writes to")
		expected = flags.Int64("expected-epoch", 0, "epoch read from status")
		timeout = flags.Duration("timeout", 10*time.Minute, "wait for the drain and the standby")
		flags.IntVar(&maxRepairs, "max-audit-repairs", 0, "mismatches the standby's last full audit may have repaired")
		flags.IntVar(&maxQueued, "max-queued", 50000, "queued changes a promotion may leave the old writer to apply")
		gates()
	case "abort", "finish":
		expected = flags.Int64("expected-epoch", 0, "epoch read from status")
	case "status", "detach":
	default:
		return usageError{errors.New(usage)}
	}
	if err := flags.Parse(args); err != nil {
		return usageError{err}
	}
	// Parsing stops at a stray word, so the flags after it would be lost.
	if flags.NArg() > 0 {
		return usageError{fmt.Errorf("unexpected argument %q", flags.Arg(0))}
	}
	if *manifestPath == "" {
		return usageError{errors.New("-manifest is required")}
	}
	manifest, err := rollout.ReadManifest(*manifestPath)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	config, err := pgxpool.ParseConfig(os.Getenv("DATABASE_URL"))
	if err != nil {
		return fmt.Errorf("DATABASE_URL: %w", err)
	}
	// detach commits one change while another connection keeps writes out.
	config.MaxConns = max(config.MaxConns, 2)
	if command == "gateway" {
		config.MaxConns = max(config.MaxConns, 16)
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return err
	}
	defer pool.Close()
	c := &coordinator{pool: pool, manifest: manifest, out: os.Stdout, heartbeat: *heartbeat}
	switch command {
	case "gateway":
		options.heartbeat, options.shadowEvery, options.maxExclude = *heartbeat, uint64(max(*every, 1)), *maxExclude
		// Every forwarded write holds one of these until the engine answers.
		forwarding := config.Copy()
		forwarding.MaxConns = max(forwarding.MaxConns, 32)
		writes, err := pgxpool.NewWithConfig(ctx, forwarding)
		if err != nil {
			return err
		}
		defer writes.Close()
		return serve(ctx, pool, writes, manifest, options, *httpAddr, *nativeAddr)
	case "check":
		results := check(ctx, pool, manifest, *from, *to)
		results.print(os.Stdout)
		if failed := results.failed(); len(failed) > 0 {
			return fmt.Errorf("%d incompatibilities", len(failed))
		}
		return nil
	case "init":
		return c.init(ctx, *writer)
	case "prepare":
		return c.prepare(ctx, *candidate)
	case "status":
		return c.status(ctx)
	case "share":
		return c.share(ctx, share, limits)
	case "promote", "rollback":
		return c.handoff(ctx, handoffOptions{to: *to, expected: *expected, rollback: command == "rollback", timeout: *timeout, thresholds: limits, maxRepairs: maxRepairs, maxQueued: maxQueued})
	case "abort":
		return c.abort(ctx, *expected, "operator request")
	case "finish":
		return c.finish(ctx, *expected)
	case "detach":
		return c.detach(ctx)
	}
	return errors.New(usage)
}

// loopbackOrPrivate keeps the gateway off public interfaces, like the engine.
func loopbackOrPrivate(address string) error {
	addr, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("listen address %q: %w", address, err)
	}
	if ip := addr.Addr(); !ip.IsLoopback() && !ip.IsPrivate() {
		return fmt.Errorf("bind only to loopback or a private network, not %s", ip)
	}
	return nil
}

func serve(ctx context.Context, pool, writes *pgxpool.Pool, manifest rollout.Manifest, options gatewayOptions, httpAddr, nativeAddr string) error {
	key := os.Getenv("FREEHIRE_SEARCHDB_GATEWAY_KEY")
	if key == "" {
		return errors.New("set FREEHIRE_SEARCHDB_GATEWAY_KEY to the key clients use")
	}
	for _, address := range []string{httpAddr, nativeAddr} {
		if err := loopbackOrPrivate(address); err != nil {
			return err
		}
	}
	g, err := newGateway(pool, writes, manifest, key, options)
	if err != nil {
		return err
	}
	if err := g.reload(ctx); err != nil {
		return err
	}
	var listen net.ListenConfig
	httpListener, err := listen.Listen(ctx, "tcp", httpAddr)
	if err != nil {
		return err
	}
	nativeListener, err := listen.Listen(ctx, "tcp", nativeAddr)
	if err != nil {
		_ = httpListener.Close()
		return err
	}
	return g.serve(ctx, httpListener, nativeListener, writeTimeout)
}

func (g *gateway) serve(ctx context.Context, httpListener, nativeListener net.Listener, grace time.Duration) (err error) {
	ctx, stop := context.WithCancel(ctx)
	// Keep watching for rollback while admitted writes drain. Client disconnects
	// must not release the write lock, but the end of the grace period must.
	draining, finish := context.WithCancel(context.WithoutCancel(ctx))
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.handleHTTP(draining, w, r)
	})
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second}
	running := make(chan struct{})
	go func() {
		defer close(running)
		g.run(draining)
	}()
	failed := make(chan error, 2)
	go func() { failed <- server.Serve(httpListener) }()
	go func() { failed <- g.serveNative(ctx, nativeListener) }()
	fmt.Printf("http=%s native=%s\n", httpListener.Addr(), nativeListener.Addr())
	select {
	case <-ctx.Done():
	case err = <-failed:
	}
	stop()
	_ = nativeListener.Close()
	shutdown, cancel := context.WithTimeout(context.Background(), grace)
	defer cancel()
	if serr := server.Shutdown(shutdown); err == nil {
		err = serr
	}
	// Shutdown does not cancel active handlers when its deadline expires.
	finish()
	<-running
	return err
}
