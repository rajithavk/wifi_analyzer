# WiFi Interference Analyzer

A single-binary Go tool that measures packet loss, latency, jitter, and connection disruptions between two laptops to prove WiFi interference patterns.

## How It Works

The tool runs in **server/client** mode on two machines connected to the same WiFi network:

1. **Server** listens on a UDP port and echoes back every probe packet it receives
2. **Client** sends 10 probe packets per second (every 100ms) and measures:
   - **Packet loss** — gaps in sequence numbers
   - **Round-trip time (RTT)** — time for probe to reach server and echo back
   - **Jitter** — variation in RTT between consecutive packets
   - **Disruption events** — periods of 3+ consecutive lost packets (indicating interference)
   - **Latency spikes** — RTT exceeding 3× the rolling median
3. On **Ctrl+C**, the client generates a **self-contained HTML report** with interactive charts

## Quick Start

### Build

```bash
# Standard build
go build -o wifi_analyzer .

# Optimized static build (recommended for deployment)
CGO_ENABLED=0 go build -ldflags="-s -w" -o wifi_analyzer .
```

### Run

```bash
# On Laptop A (server — closer to the AP, listen on all interfaces):
./wifi_analyzer --mode server --port 9999

# On Laptop A (server — bind to a specific interface):
./wifi_analyzer --mode server --bind 192.168.1.5 --port 9999

# On Laptop B (client — experiencing interference):
./wifi_analyzer --mode client --host <LAPTOP_A_IP> --port 9999

# On Laptop B (client — bind to a specific interface):
./wifi_analyzer --mode client --host <LAPTOP_A_IP> --bind 192.168.1.20 --port 9999

# Let it run during the interference period, then press Ctrl+C on the client.
# An HTML report is generated automatically.
```

### Flags

| Flag       | Default | Description                                           |
|------------|---------|-------------------------------------------------------|
| `--mode`   | *(required)* | `server` or `client`                             |
| `--host`   | *(required for client)* | Server IP address or hostname           |
| `--port`   | `9999`  | UDP port number                                       |
| `--bind`   | `0.0.0.0` (server) | Local IP address to bind to (e.g. a specific network interface) |
| `--output` | `wifi_report_<timestamp>.html` | Output report file path (client only) |

## Report Contents

The generated HTML report is **fully self-contained** (no internet required to view) and includes:

- **Summary cards** — total packets, loss %, average/p95 RTT, jitter, disruption count
- **Packet Loss Timeline** — bar chart showing loss percentage per second
- **RTT Over Time** — line chart with avg, p95, and max RTT per second
- **Interference Score** — composite metric (0 = clean, 1 = severe) combining loss, latency, and jitter
- **Disruption Events Table** — timestamped list of all connectivity interruptions with severity
- **Latency Spikes Table** — individual RTT readings exceeding 3× the median

## Interference Detection

| Severity  | Consecutive Lost | Duration (at 10pps) | Meaning                      |
|-----------|-----------------|---------------------|------------------------------|
| Warning   | 3–4 packets     | 300–400ms           | Brief interference           |
| Major     | 5–29 packets    | 500ms–2.9s          | Significant disruption       |
| Sustained | 30+ packets     | 3s+                 | Connection effectively lost  |

## Protocol

- **UDP** probe packets (40 bytes each) with magic header, sequence number, and nanosecond timestamp
- Total bandwidth: ~400 bytes/sec — negligible network overhead
- No external dependencies — the entire tool is Go stdlib only
- Chart.js is embedded in the binary at compile time for self-contained reports

## Using the Evidence

To prove WiFi interference to your IT team or ISP:

1. Run the test for 30–60 minutes during known interference periods
2. Open the HTML report in a browser
3. Look for clusters of red bars in the loss chart (interference bursts)
4. Note the disruption events table — timestamps correlate with interference
5. Compare with a baseline run during a known-good period
6. The interference score chart provides a single visual showing when problems occur
