package main

import (
	"fmt"
	"log"
	"net"
	"sync"
	"time"
)

func runClient(host string, port int, bind string, outputPath string) error {
	serverAddr := fmt.Sprintf("%s:%d", host, port)
	raddr, err := net.ResolveUDPAddr("udp", serverAddr)
	if err != nil {
		return fmt.Errorf("invalid server address %s: %w", serverAddr, err)
	}

	var laddr *net.UDPAddr
	if bind != "" {
		laddr, err = net.ResolveUDPAddr("udp", fmt.Sprintf("%s:0", bind))
		if err != nil {
			return fmt.Errorf("invalid bind address %s: %w", bind, err)
		}
	}

	conn, err := net.DialUDP("udp", laddr, raddr)
	if err != nil {
		return fmt.Errorf("failed to connect to %s: %w", serverAddr, err)
	}
	defer conn.Close()

	log.Printf("[CLIENT] Probing %s at %d packets/sec", serverAddr, DefaultRate)
	log.Printf("[CLIENT] Press Ctrl+C to stop and generate report")

	metrics := NewMetricsCollector()

	var wg sync.WaitGroup
	stopCh := make(chan struct{})

	// ── Receiver goroutine ──
	wg.Add(1)
	go func() {
		defer wg.Done()
		buf := make([]byte, 1024)
		for {
			// Set read deadline so we can check stop channel periodically
			conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
			n, err := conn.Read(buf)
			if err != nil {
				// Check if we should stop
				select {
				case <-stopCh:
					return
				default:
				}
				// Timeout is normal — just loop
				if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
					continue
				}
				continue
			}

			recvTime := time.Now()

			pkt, err := Unmarshal(buf[:n])
			if err != nil {
				continue
			}
			if pkt.Type != PacketTypeEcho {
				continue
			}

			rtt := recvTime.Sub(time.Unix(0, pkt.SendTimeNs))
			serverRecvTime := time.Unix(0, pkt.RecvTimeNs)

			metrics.RecordReceived(pkt.SeqNum, rtt, recvTime, serverRecvTime)
		}
	}()

	// ── Sender goroutine ──
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(DefaultInterval)
		defer ticker.Stop()

		var seq uint64

		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				seq++
				probe := NewProbe(seq)
				sentAt := time.Now()
				probe.SendTimeNs = sentAt.UnixNano()

				metrics.RecordSent(seq, sentAt)

				_, err := conn.Write(probe.Marshal())
				if err != nil {
					log.Printf("[CLIENT] Send error: %v", err)
				}
			}
		}
	}()

	// ── Live stats display goroutine ──
	wg.Add(1)
	go func() {
		defer wg.Done()
		statsTicker := time.NewTicker(5 * time.Second)
		defer statsTicker.Stop()

		for {
			select {
			case <-stopCh:
				return
			case <-statsTicker.C:
				printLiveStats(metrics)
			}
		}
	}()

	// Wait for shutdown signal
	<-shutdownCh

	log.Printf("[CLIENT] Stopping...")
	close(stopCh)

	// Give receiver a moment to catch last echoes
	time.Sleep(600 * time.Millisecond)
	conn.Close()
	wg.Wait()

	// Mark any remaining unacknowledged probes as lost (already marked by default)
	log.Printf("[CLIENT] Generating report...")

	// Generate report
	if outputPath == "" {
		outputPath = fmt.Sprintf("wifi_report_%s.html", time.Now().Format("20060102_150405"))
	}

	summary := metrics.ComputeSummary()
	printFinalSummary(summary)

	err = GenerateReport(metrics, outputPath)
	if err != nil {
		return fmt.Errorf("failed to generate report: %w", err)
	}
	log.Printf("[CLIENT] Report saved to %s", outputPath)

	return nil
}

func printLiveStats(m *MetricsCollector) {
	records := m.GetRecords()
	if len(records) == 0 {
		return
	}

	// Look at last 5 seconds (50 packets at 10pps)
	windowSize := 50
	if len(records) < windowSize {
		windowSize = len(records)
	}
	recent := records[len(records)-windowSize:]

	sent := len(recent)
	lost := 0
	var rttSum time.Duration
	received := 0

	for _, r := range recent {
		if r.Lost {
			lost++
		} else {
			rttSum += r.RTT
			received++
		}
	}

	lossPct := float64(lost) / float64(sent) * 100

	avgRTT := time.Duration(0)
	if received > 0 {
		avgRTT = rttSum / time.Duration(received)
	}

	totalRecords := len(records)
	totalLost := 0
	for _, r := range records {
		if r.Lost {
			totalLost++
		}
	}
	totalLossPct := float64(totalLost) / float64(totalRecords) * 100

	elapsed := time.Since(records[0].SentAt).Truncate(time.Second)

	log.Printf("[CLIENT] [%s] recent: loss=%.1f%% avg_rtt=%s | total: sent=%d lost=%d (%.1f%%)",
		elapsed, lossPct, avgRTT.Truncate(time.Microsecond), totalRecords, totalLost, totalLossPct)
}

func printFinalSummary(s Summary) {
	fmt.Println()
	fmt.Println("═══════════════════════════════════════════════════")
	fmt.Println("           WiFi Interference Test Summary         ")
	fmt.Println("═══════════════════════════════════════════════════")
	fmt.Printf("  Duration:        %s\n", s.Duration.Truncate(time.Second))
	fmt.Printf("  Packets sent:    %d\n", s.TotalSent)
	fmt.Printf("  Packets recv:    %d\n", s.TotalReceived)
	fmt.Printf("  Packets lost:    %d (%.2f%%)\n", s.TotalLost, s.LossPct)
	fmt.Println("───────────────────────────────────────────────────")
	fmt.Printf("  RTT min/avg/max: %s / %s / %s\n",
		s.MinRTT.Truncate(time.Microsecond),
		s.AvgRTT.Truncate(time.Microsecond),
		s.MaxRTT.Truncate(time.Microsecond))
	fmt.Printf("  RTT median/p95:  %s / %s\n",
		s.MedianRTT.Truncate(time.Microsecond),
		s.P95RTT.Truncate(time.Microsecond))
	fmt.Printf("  Avg jitter:      %s\n", s.AvgJitter.Truncate(time.Microsecond))
	fmt.Println("───────────────────────────────────────────────────")
	fmt.Printf("  Disruptions:     %d (total %s)\n", s.Disruptions, s.DisruptionTime.Truncate(time.Millisecond))
	fmt.Println("═══════════════════════════════════════════════════")
	fmt.Println()
}
