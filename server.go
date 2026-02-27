package main

import (
	"fmt"
	"log"
	"net"
	"sync/atomic"
	"time"
)

// ServerStats tracks server-side statistics for live display.
type ServerStats struct {
	packetsReceived atomic.Uint64
	packetsEchoed   atomic.Uint64
	errors          atomic.Uint64
	lastActivity    atomic.Int64 // UnixNano of last received packet
}

func runServer(bind string, port int) error {
	if bind == "" {
		bind = "0.0.0.0"
	}
	addr := fmt.Sprintf("%s:%d", bind, port)
	conn, err := net.ListenPacket("udp", addr)
	if err != nil {
		return fmt.Errorf("failed to listen on %s: %w", addr, err)
	}
	defer conn.Close()

	log.Printf("[SERVER] Listening on UDP %s", addr)
	log.Printf("[SERVER] Waiting for probe packets... (Ctrl+C to stop)")

	stats := &ServerStats{}
	stats.lastActivity.Store(time.Now().UnixNano())

	// Stats display ticker
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	go func() {
		for range ticker.C {
			recv := stats.packetsReceived.Load()
			echoed := stats.packetsEchoed.Load()
			errs := stats.errors.Load()
			lastAct := time.Unix(0, stats.lastActivity.Load())
			idle := time.Since(lastAct).Truncate(time.Second)
			log.Printf("[SERVER] Stats: received=%d echoed=%d errors=%d idle=%s",
				recv, echoed, errs, idle)
		}
	}()

	buf := make([]byte, 1024)
	for {
		n, remoteAddr, err := conn.ReadFrom(buf)
		if err != nil {
			// Check if the connection was closed (shutdown)
			if opErr, ok := err.(*net.OpError); ok && opErr.Err.Error() == "use of closed network connection" {
				log.Printf("[SERVER] Shutting down")
				return nil
			}
			stats.errors.Add(1)
			log.Printf("[SERVER] Read error: %v", err)
			continue
		}

		recvTime := time.Now()
		stats.packetsReceived.Add(1)
		stats.lastActivity.Store(recvTime.UnixNano())

		pkt, err := Unmarshal(buf[:n])
		if err != nil {
			stats.errors.Add(1)
			continue
		}

		if pkt.Type != PacketTypeProbe {
			continue
		}

		// Send echo back
		echo := pkt.ToEcho(recvTime)
		_, err = conn.WriteTo(echo.Marshal(), remoteAddr)
		if err != nil {
			stats.errors.Add(1)
			log.Printf("[SERVER] Write error to %s: %v", remoteAddr, err)
			continue
		}
		stats.packetsEchoed.Add(1)
	}
}
