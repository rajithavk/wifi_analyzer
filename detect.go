package main

import (
	"time"
)

// SeverityLevel classifies the severity of a disruption.
type SeverityLevel string

const (
	SeverityWarning   SeverityLevel = "Warning"
	SeverityMajor     SeverityLevel = "Major"
	SeveritySustained SeverityLevel = "Sustained"
)

// DisruptionEvent represents a period of consecutive packet loss.
type DisruptionEvent struct {
	StartTime   time.Time     `json:"start"`
	EndTime     time.Time     `json:"end"`
	Duration    time.Duration `json:"duration"`
	PacketsLost int           `json:"packets_lost"`
	StartSeq    uint64        `json:"start_seq"`
	EndSeq      uint64        `json:"end_seq"`
	Severity    SeverityLevel `json:"severity"`
}

// LatencySpike represents a single latency spike event.
type LatencySpike struct {
	Timestamp time.Time     `json:"timestamp"`
	RTT       time.Duration `json:"rtt"`
	MedianRTT time.Duration `json:"median_rtt"`
	Factor    float64       `json:"factor"` // RTT / MedianRTT
}

const (
	// Minimum consecutive lost packets to count as a disruption
	minDisruptionLoss = 5  // 500ms at 10pps
	warningLoss       = 3  // 300ms
	sustainedLoss     = 30 // 3 seconds

	// Latency spike: RTT > this factor × rolling median
	spikeFactorThreshold = 3.0
)

// DetectDisruptions scans probe records for periods of consecutive packet loss.
func DetectDisruptions(records []ProbeRecord) []DisruptionEvent {
	var events []DisruptionEvent
	var consecutiveLost int
	var runStartIdx int

	for i, r := range records {
		if r.Lost {
			if consecutiveLost == 0 {
				runStartIdx = i
			}
			consecutiveLost++
		} else {
			if consecutiveLost >= warningLoss {
				event := buildDisruptionEvent(records, runStartIdx, i-1, consecutiveLost)
				events = append(events, event)
			}
			consecutiveLost = 0
		}
	}

	// Handle trailing loss run
	if consecutiveLost >= warningLoss {
		event := buildDisruptionEvent(records, runStartIdx, len(records)-1, consecutiveLost)
		events = append(events, event)
	}

	return events
}

func buildDisruptionEvent(records []ProbeRecord, startIdx, endIdx, lost int) DisruptionEvent {
	e := DisruptionEvent{
		StartTime:   records[startIdx].SentAt,
		EndTime:     records[endIdx].SentAt,
		Duration:    records[endIdx].SentAt.Sub(records[startIdx].SentAt),
		PacketsLost: lost,
		StartSeq:    records[startIdx].SeqNum,
		EndSeq:      records[endIdx].SeqNum,
	}

	switch {
	case lost >= sustainedLoss:
		e.Severity = SeveritySustained
	case lost >= minDisruptionLoss:
		e.Severity = SeverityMajor
	default:
		e.Severity = SeverityWarning
	}

	return e
}

// DetectLatencySpikes identifies probes with RTT > spikeFactorThreshold × median.
func DetectLatencySpikes(records []ProbeRecord) []LatencySpike {
	// First, compute the overall median RTT from non-lost packets
	var rtts []time.Duration
	for _, r := range records {
		if !r.Lost {
			rtts = append(rtts, r.RTT)
		}
	}
	if len(rtts) == 0 {
		return nil
	}

	// Sort for median
	sortDurations(rtts)
	medianRTT := rtts[len(rtts)/2]
	if medianRTT == 0 {
		return nil
	}

	threshold := time.Duration(float64(medianRTT) * spikeFactorThreshold)

	var spikes []LatencySpike
	for _, r := range records {
		if r.Lost {
			continue
		}
		if r.RTT > threshold {
			spikes = append(spikes, LatencySpike{
				Timestamp: r.SentAt,
				RTT:       r.RTT,
				MedianRTT: medianRTT,
				Factor:    float64(r.RTT) / float64(medianRTT),
			})
		}
	}

	return spikes
}

func sortDurations(d []time.Duration) {
	for i := 1; i < len(d); i++ {
		for j := i; j > 0 && d[j] < d[j-1]; j-- {
			d[j], d[j-1] = d[j-1], d[j]
		}
	}
}
