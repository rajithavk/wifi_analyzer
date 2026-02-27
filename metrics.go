package main

import (
	"math"
	"sort"
	"sync"
	"time"
)

// ProbeRecord stores the result of a single probe.
type ProbeRecord struct {
	SeqNum   uint64
	SentAt   time.Time
	RTT      time.Duration // zero if lost
	Lost     bool
	RecvAt   time.Time // when the echo was received (zero if lost)
	ServerAt time.Time // server-side receive time (zero if lost)
}

// TimeBucket aggregates metrics over a 1-second window.
type TimeBucket struct {
	Timestamp   time.Time     `json:"t"`  // bucket start time
	Sent        int           `json:"s"`  // probes sent in this bucket
	Lost        int           `json:"l"`  // probes lost
	LossPct     float64       `json:"lp"` // loss percentage 0-100
	AvgRTT      float64       `json:"ar"` // average RTT in ms
	MaxRTT      float64       `json:"mr"` // max RTT in ms
	P95RTT      float64       `json:"pr"` // 95th percentile RTT in ms
	MinRTT      float64       `json:"nr"` // min RTT in ms
	AvgJitter   float64       `json:"aj"` // average jitter in ms
	Score       float64       `json:"sc"` // interference score 0-1
}

// Summary holds overall test statistics.
type Summary struct {
	StartTime      time.Time
	EndTime        time.Time
	Duration       time.Duration
	TotalSent      int
	TotalReceived  int
	TotalLost      int
	LossPct        float64
	MinRTT         time.Duration
	AvgRTT         time.Duration
	MaxRTT         time.Duration
	P95RTT         time.Duration
	MedianRTT      time.Duration
	AvgJitter      time.Duration
	Disruptions    int
	DisruptionTime time.Duration
}

// MetricsCollector collects probe results in a thread-safe manner.
type MetricsCollector struct {
	mu        sync.Mutex
	records   []ProbeRecord
	startTime time.Time
	nextSeq   uint64 // next expected sequence number for loss tracking

	// Rolling window for median RTT (last 100 samples)
	recentRTTs []time.Duration
}

// NewMetricsCollector creates a new collector.
func NewMetricsCollector() *MetricsCollector {
	return &MetricsCollector{
		records:    make([]ProbeRecord, 0, 10000),
		startTime:  time.Now(),
		recentRTTs: make([]time.Duration, 0, 100),
	}
}

// RecordSent marks a probe as sent (initially lost until echo arrives).
func (m *MetricsCollector) RecordSent(seq uint64, sentAt time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.records = append(m.records, ProbeRecord{
		SeqNum: seq,
		SentAt: sentAt,
		Lost:   true, // will be updated when echo arrives
	})
}

// RecordReceived updates a probe record with the echo response.
func (m *MetricsCollector) RecordReceived(seq uint64, rtt time.Duration, recvAt time.Time, serverAt time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Find the record by sequence number (search from the end — most recent)
	for i := len(m.records) - 1; i >= 0; i-- {
		if m.records[i].SeqNum == seq {
			m.records[i].RTT = rtt
			m.records[i].Lost = false
			m.records[i].RecvAt = recvAt
			m.records[i].ServerAt = serverAt
			break
		}
	}

	// Update rolling RTT window
	m.recentRTTs = append(m.recentRTTs, rtt)
	if len(m.recentRTTs) > 100 {
		m.recentRTTs = m.recentRTTs[1:]
	}
}

// RollingMedianRTT returns the median RTT of the last 100 samples.
func (m *MetricsCollector) RollingMedianRTT() time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()

	if len(m.recentRTTs) == 0 {
		return 0
	}

	sorted := make([]time.Duration, len(m.recentRTTs))
	copy(sorted, m.recentRTTs)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	return sorted[len(sorted)/2]
}

// GetRecords returns a copy of all records.
func (m *MetricsCollector) GetRecords() []ProbeRecord {
	m.mu.Lock()
	defer m.mu.Unlock()

	result := make([]ProbeRecord, len(m.records))
	copy(result, m.records)
	return result
}

// ComputeBuckets aggregates records into 1-second time buckets.
func (m *MetricsCollector) ComputeBuckets() []TimeBucket {
	records := m.GetRecords()
	if len(records) == 0 {
		return nil
	}

	startTime := records[0].SentAt.Truncate(time.Second)
	endTime := records[len(records)-1].SentAt.Truncate(time.Second).Add(time.Second)

	bucketCount := int(endTime.Sub(startTime).Seconds()) + 1
	buckets := make([]TimeBucket, 0, bucketCount)

	// Group records by second
	type bucketData struct {
		sent    int
		lost    int
		rtts    []float64 // in milliseconds
		jitters []float64 // in milliseconds
	}

	groups := make(map[int64]*bucketData)

	var prevRTT float64
	firstRTT := true

	for _, r := range records {
		sec := r.SentAt.Truncate(time.Second).Unix()
		g, ok := groups[sec]
		if !ok {
			g = &bucketData{}
			groups[sec] = g
		}
		g.sent++

		if r.Lost {
			g.lost++
		} else {
			rttMs := float64(r.RTT.Microseconds()) / 1000.0
			g.rtts = append(g.rtts, rttMs)

			if !firstRTT {
				jitter := math.Abs(rttMs - prevRTT)
				g.jitters = append(g.jitters, jitter)
			}
			prevRTT = rttMs
			firstRTT = false
		}
	}

	// Compute overall median RTT for interference score normalization
	var allRTTs []float64
	for _, g := range groups {
		allRTTs = append(allRTTs, g.rtts...)
	}
	sort.Float64s(allRTTs)
	overallMedianRTT := 1.0 // avoid division by zero
	if len(allRTTs) > 0 {
		overallMedianRTT = allRTTs[len(allRTTs)/2]
		if overallMedianRTT < 0.001 {
			overallMedianRTT = 0.001
		}
	}

	// Build sorted bucket list
	for sec := startTime.Unix(); sec <= endTime.Unix(); sec++ {
		g, ok := groups[sec]
		if !ok {
			continue
		}

		b := TimeBucket{
			Timestamp: time.Unix(sec, 0),
			Sent:      g.sent,
			Lost:      g.lost,
		}

		if g.sent > 0 {
			b.LossPct = float64(g.lost) / float64(g.sent) * 100.0
		}

		if len(g.rtts) > 0 {
			sort.Float64s(g.rtts)
			b.MinRTT = g.rtts[0]
			b.MaxRTT = g.rtts[len(g.rtts)-1]

			sum := 0.0
			for _, v := range g.rtts {
				sum += v
			}
			b.AvgRTT = sum / float64(len(g.rtts))

			p95idx := int(float64(len(g.rtts)) * 0.95)
			if p95idx >= len(g.rtts) {
				p95idx = len(g.rtts) - 1
			}
			b.P95RTT = g.rtts[p95idx]
		}

		if len(g.jitters) > 0 {
			sum := 0.0
			for _, v := range g.jitters {
				sum += v
			}
			b.AvgJitter = sum / float64(len(g.jitters))
		}

		// Interference score
		lossComponent := 0.0
		if g.sent > 0 {
			lossComponent = float64(g.lost) / float64(g.sent)
		}
		rttComponent := 0.0
		if b.P95RTT > 0 {
			rttComponent = b.P95RTT / overallMedianRTT
			if rttComponent > 1.0 {
				rttComponent = math.Min(rttComponent/10.0, 1.0) // normalize
			} else {
				rttComponent = 0
			}
		}
		jitterComponent := 0.0
		if b.AvgJitter > 0 {
			jitterComponent = b.AvgJitter / overallMedianRTT
			if jitterComponent > 1.0 {
				jitterComponent = math.Min(jitterComponent/10.0, 1.0)
			} else {
				jitterComponent = 0
			}
		}
		b.Score = math.Min(0.5*lossComponent+0.3*rttComponent+0.2*jitterComponent, 1.0)

		buckets = append(buckets, b)
	}

	return buckets
}

// ComputeSummary computes overall test statistics.
func (m *MetricsCollector) ComputeSummary() Summary {
	records := m.GetRecords()
	if len(records) == 0 {
		return Summary{}
	}

	s := Summary{
		StartTime: records[0].SentAt,
		EndTime:   records[len(records)-1].SentAt,
		TotalSent: len(records),
	}
	s.Duration = s.EndTime.Sub(s.StartTime)

	var rtts []time.Duration
	var prevRTT time.Duration
	var jitterSum time.Duration
	jitterCount := 0
	firstRTT := true

	for _, r := range records {
		if r.Lost {
			s.TotalLost++
		} else {
			s.TotalReceived++
			rtts = append(rtts, r.RTT)

			if !firstRTT {
				j := r.RTT - prevRTT
				if j < 0 {
					j = -j
				}
				jitterSum += j
				jitterCount++
			}
			prevRTT = r.RTT
			firstRTT = false
		}
	}

	if s.TotalSent > 0 {
		s.LossPct = float64(s.TotalLost) / float64(s.TotalSent) * 100.0
	}

	if len(rtts) > 0 {
		sort.Slice(rtts, func(i, j int) bool { return rtts[i] < rtts[j] })
		s.MinRTT = rtts[0]
		s.MaxRTT = rtts[len(rtts)-1]
		s.MedianRTT = rtts[len(rtts)/2]

		var sum time.Duration
		for _, r := range rtts {
			sum += r
		}
		s.AvgRTT = sum / time.Duration(len(rtts))

		p95idx := int(float64(len(rtts)) * 0.95)
		if p95idx >= len(rtts) {
			p95idx = len(rtts) - 1
		}
		s.P95RTT = rtts[p95idx]
	}

	if jitterCount > 0 {
		s.AvgJitter = jitterSum / time.Duration(jitterCount)
	}

	// Disruption stats
	events := DetectDisruptions(records)
	s.Disruptions = len(events)
	for _, e := range events {
		s.DisruptionTime += e.Duration
	}

	return s
}
