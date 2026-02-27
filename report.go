package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"strings"
	"time"
)

//go:embed assets/report.html.tmpl
var reportTemplate string

//go:embed assets/chart.min.js
var chartJS string

// ── Template data structures ──

type ReportData struct {
	GeneratedAt  string
	ChartJS      template.JS
	BucketsJSON  template.JS
	Summary      ReportSummary
	Events       []ReportEvent
	Spikes       []ReportSpike
	LimitedSpikes []ReportSpike
}

type ReportSummary struct {
	DurationStr      string
	TotalSent        int
	TotalReceived    int
	TotalLost        int
	LossPct          float64
	LossClass        string
	AvgRTTStr        string
	P95RTTStr        string
	MaxRTTStr        string
	MinRTTStr        string
	MedianRTTStr     string
	AvgJitterStr     string
	Disruptions      int
	DisruptionTimeStr string
	LatencySpikes    int
}

type ReportEvent struct {
	StartTimeStr string
	DurationStr  string
	PacketsLost  int
	Severity     string
}

type ReportSpike struct {
	TimeStr   string
	RTTStr    string
	MedianStr string
	FactorStr string
}

// ── Bucket JSON format for Chart.js ──

type BucketJSON struct {
	T  string  `json:"t"`
	LP float64 `json:"lp"`
	AR float64 `json:"ar"`
	MR float64 `json:"mr"`
	PR float64 `json:"pr"`
	NR float64 `json:"nr"`
	AJ float64 `json:"aj"`
	SC float64 `json:"sc"`
}

// GenerateReport creates a self-contained HTML report file.
func GenerateReport(m *MetricsCollector, outputPath string) error {
	records := m.GetRecords()
	if len(records) == 0 {
		return fmt.Errorf("no data collected")
	}

	summary := m.ComputeSummary()
	buckets := m.ComputeBuckets()
	disruptions := DetectDisruptions(records)
	spikes := DetectLatencySpikes(records)

	// Build template data
	data := ReportData{
		GeneratedAt: time.Now().Format("2006-01-02 15:04:05"),
		ChartJS:     template.JS(chartJS),
	}

	// Summary
	data.Summary = ReportSummary{
		DurationStr:      summary.Duration.Truncate(time.Second).String(),
		TotalSent:        summary.TotalSent,
		TotalReceived:    summary.TotalReceived,
		TotalLost:        summary.TotalLost,
		LossPct:          summary.LossPct,
		AvgRTTStr:        fmtMs(summary.AvgRTT),
		P95RTTStr:        fmtMs(summary.P95RTT),
		MaxRTTStr:        fmtMs(summary.MaxRTT),
		MinRTTStr:        fmtMs(summary.MinRTT),
		MedianRTTStr:     fmtMs(summary.MedianRTT),
		AvgJitterStr:     fmtMs(summary.AvgJitter),
		Disruptions:      summary.Disruptions,
		DisruptionTimeStr: summary.DisruptionTime.Truncate(time.Millisecond).String(),
		LatencySpikes:    len(spikes),
	}

	// Loss severity class for coloring
	switch {
	case summary.LossPct > 10:
		data.Summary.LossClass = "value-bad"
	case summary.LossPct > 2:
		data.Summary.LossClass = "value-warn"
	default:
		data.Summary.LossClass = "value-good"
	}

	// Buckets JSON for charts
	bucketsJSON := make([]BucketJSON, len(buckets))
	for i, b := range buckets {
		bucketsJSON[i] = BucketJSON{
			T:  b.Timestamp.Format("15:04:05"),
			LP: roundTo(b.LossPct, 1),
			AR: roundTo(b.AvgRTT, 2),
			MR: roundTo(b.MaxRTT, 2),
			PR: roundTo(b.P95RTT, 2),
			NR: roundTo(b.MinRTT, 2),
			AJ: roundTo(b.AvgJitter, 2),
			SC: roundTo(b.Score, 3),
		}
	}

	jsonBytes, err := json.Marshal(bucketsJSON)
	if err != nil {
		return fmt.Errorf("failed to marshal buckets: %w", err)
	}
	data.BucketsJSON = template.JS(jsonBytes)

	// Disruption events
	for _, e := range disruptions {
		data.Events = append(data.Events, ReportEvent{
			StartTimeStr: e.StartTime.Format("15:04:05.000"),
			DurationStr:  e.Duration.Truncate(time.Millisecond).String(),
			PacketsLost:  e.PacketsLost,
			Severity:     string(e.Severity),
		})
	}

	// Latency spikes
	for _, s := range spikes {
		data.Spikes = append(data.Spikes, ReportSpike{
			TimeStr:   s.Timestamp.Format("15:04:05.000"),
			RTTStr:    fmtMs(s.RTT),
			MedianStr: fmtMs(s.MedianRTT),
			FactorStr: fmt.Sprintf("%.1f", s.Factor),
		})
	}

	// Limit displayed spikes to 50
	data.LimitedSpikes = data.Spikes
	if len(data.LimitedSpikes) > 50 {
		data.LimitedSpikes = data.LimitedSpikes[:50]
	}

	// Parse and execute template
	funcMap := template.FuncMap{
		"inc": func(i int) int { return i + 1 },
		"lower": func(s string) string { return strings.ToLower(s) },
	}

	tmpl, err := template.New("report").Funcs(funcMap).Parse(reportTemplate)
	if err != nil {
		return fmt.Errorf("failed to parse template: %w", err)
	}

	f, err := os.Create(outputPath)
	if err != nil {
		return fmt.Errorf("failed to create %s: %w", outputPath, err)
	}
	defer f.Close()

	if err := tmpl.Execute(f, data); err != nil {
		return fmt.Errorf("failed to render template: %w", err)
	}

	return nil
}

func fmtMs(d time.Duration) string {
	ms := float64(d.Microseconds()) / 1000.0
	if ms >= 100 {
		return fmt.Sprintf("%.0f", ms)
	}
	if ms >= 10 {
		return fmt.Sprintf("%.1f", ms)
	}
	return fmt.Sprintf("%.2f", ms)
}

func roundTo(v float64, decimals int) float64 {
	pow := 1.0
	for i := 0; i < decimals; i++ {
		pow *= 10
	}
	return float64(int(v*pow+0.5)) / pow
}

// Ensure embed is used (compiler directive forces import)
var _ embed.FS
