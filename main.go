package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
)

// shutdownCh is closed when a termination signal is received.
var shutdownCh = make(chan struct{})

func main() {
	mode := flag.String("mode", "", "Run mode: 'server' or 'client'")
	host := flag.String("host", "", "Server IP/hostname (client mode only)")
	port := flag.Int("port", DefaultPort, "UDP port number")
	bind := flag.String("bind", "", "Local IP address to bind to (e.g. 0.0.0.0, 192.168.1.5). Server default: 0.0.0.0 (all interfaces)")
	output := flag.String("output", "", "Output report file path (client mode, default: wifi_report_<timestamp>.html)")

	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, `WiFi Interference Analyzer
Measures packet loss, latency, and jitter between two hosts to detect WiFi interference.

Usage:
  Server:  %s --mode server [--bind 0.0.0.0] [--port 9999]
  Client:  %s --mode client --host <server-ip> [--bind 192.168.1.5] [--port 9999] [--output report.html]

Flags:
`, os.Args[0], os.Args[0])
		flag.PrintDefaults()
		fmt.Fprintln(os.Stderr, `
Examples:
  # On the server laptop (listen on all interfaces):
  wifi_analyzer --mode server --port 9999

  # On the server laptop (bind to specific interface):
  wifi_analyzer --mode server --bind 192.168.1.5 --port 9999

  # On the client laptop:
  wifi_analyzer --mode client --host 192.168.1.10 --port 9999

  # On the client laptop (bind to specific interface):
  wifi_analyzer --mode client --host 192.168.1.10 --bind 192.168.1.20 --port 9999

  # Press Ctrl+C on the client to stop and generate the HTML report.
`)
	}
	flag.Parse()

	if *mode == "" {
		flag.Usage()
		os.Exit(1)
	}

	// Set up signal handler
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		sig := <-sigCh
		log.Printf("Received signal: %s", sig)
		close(shutdownCh)
	}()

	var err error
	switch *mode {
	case "server":
		go func() {
			<-shutdownCh
			log.Println("[SERVER] Shutting down gracefully...")
			os.Exit(0)
		}()
		err = runServer(*bind, *port)
	case "client":
		if *host == "" {
			fmt.Fprintln(os.Stderr, "Error: --host is required in client mode")
			os.Exit(1)
		}
		// Validate host
		if net.ParseIP(*host) == nil {
			// Try resolving as hostname
			addrs, lookupErr := net.LookupHost(*host)
			if lookupErr != nil || len(addrs) == 0 {
				fmt.Fprintf(os.Stderr, "Error: cannot resolve host %q: %v\n", *host, lookupErr)
				os.Exit(1)
			}
			log.Printf("Resolved %s → %s", *host, addrs[0])
		}
		err = runClient(*host, *port, *bind, *output)
	default:
		fmt.Fprintf(os.Stderr, "Error: invalid mode %q (must be 'server' or 'client')\n", *mode)
		os.Exit(1)
	}

	if err != nil {
		log.Fatalf("Error: %v", err)
	}
}
