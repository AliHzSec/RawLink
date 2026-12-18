# rawlink

**Raw packets. Reliable transport.**

[![Go](https://img.shields.io/badge/Go-1.27+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![License](https://img.shields.io/github/license/AliHzSec/rawlink)](LICENSE)
[![CI](https://github.com/AliHzSec/rawlink/actions/workflows/ci.yml/badge.svg)](https://github.com/AliHzSec/rawlink/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/AliHzSec/rawlink?include_prereleases&sort=semver)](https://github.com/AliHzSec/rawlink/releases)
[![Go Report Card](https://goreportcard.com/badge/github.com/AliHzSec/rawlink)](https://goreportcard.com/report/github.com/AliHzSec/rawlink)

**rawlink** is a Linux-only, packet-based tunneling implementation written in Go. It crafts and captures TCP packets directly using raw sockets and `libpcap`, bypassing the host's conventional TCP connection handling.

It uses KCP for reliable, encrypted transport and smux for connection multiplexing, providing SOCKS5 proxying, port forwarding, and reverse tunneling.

> [!WARNING]
> rawlink is under active development (`v0.x`). APIs, configuration formats, and the wire protocol may change between minor releases. It is not yet recommended for production environments.

---

## Features

- **Raw Packet Transport** — Direct TCP packet crafting and capture using raw sockets and `libpcap`.
- **Reliable Transport** — KCP-based delivery with retransmission and congestion control.
- **Encryption** — Multiple encryption modes, including AES-GCM and Salsa20.
- **Multiplexing** — Multiple streams over a single transport connection using smux.
- **SOCKS5 Proxy** — Expose a local SOCKS5 proxy for applications.
- **Port Forwarding** — Forward local TCP and UDP traffic through the tunnel.
- **Reverse Mode** — Allow the server to initiate the tunnel.
- **Multiple Connections** — Aggregate transport connections for improved throughput.
- **Forward Error Correction** — Reduce retransmission overhead on lossy networks.
- **Auto-tuning** — Benchmark network conditions and generate recommended KCP settings.
- **Diagnostics** — Packet capture, decoding, connectivity tests, and version information.

## Architecture

rawlink captures packets at the packet-socket layer rather than relying on conventional kernel TCP connections.

```mermaid
flowchart TB
    APP["Applications"]
    PROXY["SOCKS5 / Port Forwarding"]
    SMUX["smux Multiplexing"]
    KCP["KCP Transport"]
    CRYPTO["Encryption"]
    PACKET["Raw TCP Packet Layer"]
    PCAP["libpcap / Raw Sockets"]
    NIC["Network Interface"]

    APP --> PROXY
    PROXY --> SMUX
    SMUX --> KCP
    KCP --> CRYPTO
    CRYPTO --> PACKET
    PACKET --> PCAP
    PCAP --> NIC
```

The packet capture mechanism can receive packet copies independently of the conventional TCP socket path. This makes rawlink useful for network experimentation and security research involving certain firewall and connection-tracking behaviors.

## Supported Platforms

rawlink currently supports Linux only.

| Platform | Architectures | Packet Backend |
|---|---|---|
| Linux | amd64, arm64, armv7 | libpcap / raw sockets |

**Requirements:**
- Linux on both client and server.
- `CAP_NET_RAW` or root privileges.
- A routable network interface.
- `libpcap` development headers and a C compiler when building from source.

Release binaries statically link libpcap, so a separate runtime installation is not required.

Windows and macOS are not supported.

---

## Getting Started

### 1. Download

Download the appropriate binary from the [latest release](https://github.com/AliHzSec/rawlink/releases/latest).

Available release artifacts include SHA-256 checksums, Sigstore signatures, and GitHub artifact attestations.

### 2. Identify Network Information

Both endpoints require their network interface, local IPv4 address, and gateway MAC address.

```bash
# Network interfaces and IP addresses
ip addr

# Default gateway
ip route show default

# Gateway MAC address
ip neigh show
```

Use the relevant interface, local address, and gateway MAC in your configuration.

### 3. Configure the Server

Create `server.yaml`:

```yaml
role: server

log:
  level: info

listen:
  addr: ":9999"

network:
  interface: "eth0"
  ipv4:
    addr: "10.0.0.100:9999"
    router_mac: "aa:bb:cc:dd:ee:ff"

transport:
  protocol: kcp
  kcp:
    block: aes-128-gcm
    key: "REPLACE_WITH_A_SHARED_SECRET"
```

Replace the example network values with your actual server configuration.

### 4. Configure the Client

Create `client.yaml`:

```yaml
role: client

log:
  level: info

socks5:
  - listen: "127.0.0.1:1080"

network:
  interface: "eth0"
  ipv4:
    addr: "192.168.1.100:0"
    router_mac: "aa:bb:cc:dd:ee:ff"

server:
  addr: "10.0.0.100:9999"

transport:
  protocol: kcp
  kcp:
    block: aes-128-gcm
    key: "REPLACE_WITH_A_SHARED_SECRET"
```

The client and server must use the same encryption algorithm and secret key.

### 5. Configure the Firewall

The Linux kernel may generate TCP RST packets for traffic that rawlink handles independently. Connection tracking can also interfere with packet delivery.

Apply the following rules on the server, replacing `9999` with the configured server port:

```bash
PORT=9999

# Disable connection tracking
iptables -t raw -A PREROUTING -p tcp --dport "$PORT" -j NOTRACK
iptables -t raw -A OUTPUT -p tcp --sport "$PORT" -j NOTRACK

# Drop kernel-generated TCP RST packets
iptables -t mangle -A OUTPUT \
  -p tcp --sport "$PORT" \
  --tcp-flags RST RST -j DROP
```

> [!IMPORTANT]
> Use a dedicated, non-standard port for rawlink. Avoid ports such as `80` and `443`, since broad firewall rules may interfere with unrelated outgoing traffic. Ensure that the cloud provider's firewall or security group also permits the required traffic.

Make the rules persistent using your distribution's firewall management mechanism.

### 6. Start rawlink

**Server:**

```bash
sudo ./rawlink_linux_amd64 run -c server.yaml
```

**Client:**

```bash
sudo ./rawlink_linux_amd64 run -c client.yaml
```

Replace the binary name with the artifact matching your architecture.

### 7. Test the Connection

Use the local SOCKS5 proxy:

```bash
curl -v https://httpbin.org/ip \
  --proxy socks5h://127.0.0.1:1080
```

The returned IP should correspond to the server's public IP address.

---

## Command-Line Interface

```bash
rawlink <command> [arguments]
```

| Command | Description |
|---|---|
| `run` | Start the client or server. |
| `optimize` | Benchmark the network and recommend KCP settings. |
| `secret` | Generate a cryptographically secure secret key. |
| `ping` | Test connectivity with a single packet. |
| `dump` | Capture and decode rawlink packets. |
| `version` | Display version and build information. |

### Network Auto-tuning

The `optimize` command benchmarks the network path and recommends transport settings based on measured conditions.

It runs on both endpoints, using their existing configurations, and tests a set of KCP profiles in normal and reverse modes.

Metrics include:

- RTT and jitter.
- Upload and download throughput.
- KCP retransmission rate.
- Local and peer system information.
- Overall profile scores and confidence level.

```bash
# Start the server first, then the client
sudo ./rawlink optimize -c config.yaml
```

**Available options:**

| Option | Description |
|---|---|
| `--diag-port` | Base diagnostic port. Defaults to tunnel port + 1. |
| `--destination` | Override the peer address on the client. |
| `--modes` | Tunnel modes to benchmark: `normal,reverse`. |
| `--window` | Throughput measurement window per direction. |
| `--max-mb` | Maximum transferred data per direction and profile. |
| `--output` | Save the benchmark report. |
| `--write-config` | Export the recommended transport configuration. |

**Diagnostic port requirements:**

Each benchmark profile uses a separate port. With the current six profiles, open the range:

```text
[diag-port, diag-port + 12]
```

For example, with `--diag-port 9999`, the required range is `9999–10011`.

Apply the same `NOTRACK` and RST-drop firewall rules to the entire range on both endpoints. The `optimize` command does not create or remove firewall rules.

Reverse-mode benchmarking requires `client.addr` in the server configuration.

---

## Configuration

rawlink uses a unified YAML configuration format. The `role` field is mandatory:

```yaml
role: client
```

Supported roles:

- `client`
- `server`

Complete configuration examples:

- [Client configuration](example/client.yaml.example)
- [Server configuration](example/server.yaml.example)

### Encryption

The `transport.kcp.block` option selects the transport cipher.

| Cipher | Description |
|---|---|
| `aes-128-gcm` | Authenticated AES-128-GCM. Recommended default. |
| `aes`, `aes-128`, `aes-192` | AES encryption using CFB mode. |
| `salsa20` | Stream cipher; suitable for CPUs without AES-NI. |
| `sm4` | SM4 block cipher. |
| `twofish`, `blowfish`, `cast5` | Legacy ciphers. |
| `3des`, `tea`, `xtea` | Legacy ciphers; not recommended. |
| `xor` | Reversible obfuscation, not encryption. |
| `none` | Unencrypted transport with protocol header. |
| `null` | Raw transport without encryption or protocol header. |

Keys are derived from `transport.kcp.key` using PBKDF2 with 100,000 iterations and SHA-256.

> [!CAUTION]
> `none` and `null` disable transport authentication. Do not use them when the tunneled payload does not provide its own encryption and authentication.

### Performance Tuning

The following settings can be adjusted according to network conditions:

| Setting | Purpose |
|---|---|
| `transport.kcp.sndwnd` | Send window size. |
| `transport.kcp.rcvwnd` | Receive window size. |
| `transport.kcp.mtu` | Maximum transmission unit. |
| `transport.kcp.dshard` | FEC data shard count. |
| `transport.kcp.pshard` | FEC parity shard count. |
| `transport.kcp` mode | Congestion and latency behavior. |
| `transport.conn` | Number of transport connections. |
| `smuxbuf` / `streambuf` | Stream and multiplexing buffers. |

**Recommendations:**

- Increase receive and send windows for high-bandwidth, high-latency links.
- Use multiple connections to aggregate throughput.
- Enable FEC on lossy networks.
- Use `fast2` or `fast3` when lower latency is more important than bandwidth efficiency.
- Avoid excessive window sizes, which can increase memory usage and bufferbloat.

### TCP Flag Cycling

The following settings control the TCP flags used for outgoing packets:

```yaml
network:
  tcp:
    local_flag: ["PA"]
    remote_flag: ["PA"]
```

Common flag combinations:

| Flags | Meaning |
|---|---|
| `PA` | Push + ACK |
| `S` | SYN |
| `A` | ACK |

Multiple values can be configured to cycle through different flag combinations.

### Reverse Mode

Reverse mode changes which endpoint initiates the transport connection.

| Role | Normal Mode | Reverse Mode |
|---|---|---|
| Client | Connects to the server | Listens for the server |
| Server | Listens for the client | Connects to the client |

Enable it on both endpoints:

```yaml
reverse: true
```

**Reverse client example:**

```yaml
role: client
reverse: true

listen:
  addr: ":9998"

forward:
  - listen: "0.0.0.0:2083"
    target: "127.0.0.1:1194"
    protocol: tcp

network:
  ipv4:
    addr: "203.0.113.10:9998"
```

**Reverse server example:**

```yaml
role: server
reverse: true

client:
  addr: "203.0.113.10:9998"

network:
  ipv4:
    addr: "198.51.100.20:0"

transport:
  conn: 4
```

Replace the example addresses with your actual network configuration.

**Reverse mode notes:**

- Firewall rules must be applied to the reverse client instead of the server.
- The reverse server uses the remote port when matching packets:

```bash
PORT=9998

iptables -t raw -A PREROUTING -p tcp --sport "$PORT" -j NOTRACK
iptables -t raw -A OUTPUT -p tcp --dport "$PORT" -j NOTRACK

iptables -t mangle -A OUTPUT \
  -p tcp --dport "$PORT" \
  --tcp-flags RST RST -j DROP
```

- Client-side connections wait up to 10 seconds for the server before closing.
- `network.tcp.remote_flag` is not exchanged in reverse mode.
- `rawlink dump` must run on the listening endpoint.
- `rawlink ping` is unavailable in reverse mode.

---

## Troubleshooting

| Problem | Possible Solution |
|---|---|
| Permission denied | Run with root privileges or grant `CAP_NET_RAW`. |
| Connection timeout | Verify network addresses, interface names, gateway MAC addresses, and firewall rules. |
| Transport mismatch | Ensure both endpoints use the same protocol, cipher, and secret key. |
| No packets received | Check server port configuration and cloud firewall rules. |
| Port conflicts | Use port `0` for automatic local port assignment where applicable. |
| `ENOBUFS` | Increase the interface transmit queue and use a fair queuing discipline. |

**Diagnose packet delivery:**

```bash
# Test connectivity
sudo ./rawlink ping -c config.yaml

# Capture and inspect packets
sudo ./rawlink dump -p 9999
```

**Reduce local transmit queue bottlenecks:**

```bash
sudo ip link set dev eth0 txqueuelen 10000
sudo tc qdisc replace dev eth0 root fq
```

Replace `eth0` with your network interface.

---

## Building from Source

**Requirements:**
- Go 1.27+
- GCC or another C compiler.
- `libpcap` development headers.
- CGO enabled.

**Install dependencies:**

```bash
# Debian / Ubuntu
sudo apt-get install -y build-essential libpcap-dev

# Fedora / RHEL
sudo dnf install -y gcc libpcap-devel

# Arch Linux
sudo pacman -S --needed base-devel libpcap
```

**Build:**

```bash
CGO_ENABLED=1 go build -o rawlink ./cmd

./rawlink version
```

`CGO_ENABLED=0` is not supported.

To reproduce the fully static Linux release binaries, use the musl-based build environment defined in [release.yml](.github/workflows/release.yml).

---

## Development

**Run checks locally:**

```bash
go vet ./...
golangci-lint run
go test -race ./...
go build ./...
```

**Contribution workflow:**

1. Create a branch from `master` using `<type>/<description>`.
2. Follow [Conventional Commits](https://www.conventionalcommits.org/).
3. Open a pull request against `master`.
4. Ensure CI checks pass.
5. Merge using squash merge.

Example branch names:

```text
feat/udp-batching
fix/packet-decoding
docs/configuration
```

---

## Releases & Verification

rawlink follows [Semantic Versioning](https://semver.org/).

| Version | Changes |
|---|---|
| `v0.x.y` | Development releases; minor versions may introduce breaking changes. |
| `v1.0.0+` | Stable API and compatibility expectations. |

**Create a release tag:**

```bash
git tag -a v0.1.0 -m "v0.1.0"
git push origin v0.1.0
```

Pushing a version tag triggers the release workflow.

Each release includes:

- Linux binaries for amd64, arm64, and armv7.
- Compressed `.tar.gz` archives.
- SHA-256 checksums.
- Sigstore signatures.
- GitHub artifact attestations.
- Automatically generated release notes.

### Verify Release Artifacts

Install [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) and [GitHub CLI](https://cli.github.com/) first.

```bash
# Verify the checksum signature
cosign verify-blob \
  --bundle SHA256SUMS.cosign.bundle \
  --certificate-identity-regexp 'https://github.com/AliHzSec/rawlink' \
  --certificate-oidc-issuer 'https://token.actions.githubusercontent.com' \
  SHA256SUMS

# Verify archive checksums
sha256sum --ignore-missing -c SHA256SUMS

# Verify GitHub build provenance
gh attestation verify <ARCHIVE> --repo AliHzSec/rawlink
```

---

## CI/CD

rawlink uses GitHub Actions for automated testing and releases.

| Workflow | Trigger | Jobs |
|---|---|---|
| [CI](.github/workflows/ci.yml) | Pushes and pull requests to `master` | Vet, lint, race tests, build |
| [Release](.github/workflows/release.yml) | Version tags (`v*.*.*`) | Cross-compilation, packaging, signing, attestations, publishing |

Both workflows use least-privilege permissions and pin third-party actions to full commit SHAs.

---

## Acknowledgments

The packet-based tunneling approach is inspired by [gfw_resist_tcp_proxy](https://github.com/GFW-knocker/gfw_resist_tcp_proxy).

rawlink builds on the following projects:

- [libpcap](https://github.com/the-tcpdump-group/libpcap) — Packet capture and injection.
- [gopacket](https://github.com/gopacket/gopacket) — Packet crafting and decoding.
- [kcp-go](https://github.com/xtaci/kcp-go) — Reliable transport and encryption.
- [smux](https://github.com/xtaci/smux) — Stream multiplexing.

---

## License

Distributed under the [MIT License](LICENSE).


