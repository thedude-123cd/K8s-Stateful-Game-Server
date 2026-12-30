# Fedora Server Datapath & Unity ↔ Go Lightweight RUDP Netcode Reference

Use this reference whenever designing or implementing `infra/fedora/`, `matchmaker-gateway/`, `gameserver/` UDP tick loops, `loadtest/` bots, or `demo-unity-bridge/*.cs`.

---

## 1. Layer 1 — Fedora Linux & Kubernetes/Agones Datapath

### 1.1 Packet Path (`hostPort` Bypass)
- **Never route real-time game UDP packets through Kubernetes `ClusterIP` / `Ingress`**.
- Agones binds a dynamic host UDP port (`7000–8000`) directly on the Fedora worker node NIC (`hostPort`) and forwards straight into the `GameServer` Pod network namespace (`< 0.5 ms` overhead).
- Prefer **Cilium CNI (eBPF)** on K3s/Fedora when available to avoid long `iptables` chains and `nf_conntrack` contention under high PPS (*packets per second*).
- Isolate `agones-system` and monitoring pods from GameServer nodes via `taints`/`tolerations` and `nodeSelector` to prevent *noisy-neighbor* CPU throttling jitter on the game server's fixed tick loop (`20 Hz`).

### 1.2 Fedora `firewalld` & `sysctl` Baseline (`infra/fedora/`)
- Open UDP allocation port range cleanly via `firewalld` (keep SELinux `Enforcing`):
  ```bash
  sudo firewall-cmd --permanent --add-port=7000-8000/udp
  sudo firewall-cmd --reload
  ```
- Tune UDP socket ring buffers in `/etc/sysctl.d/99-agones-gameserver.conf` to prevent burst drops during *Flash Crowds*:
  ```ini
  net.core.rmem_max = 16777216
  net.core.wmem_max = 16777216
  net.core.rmem_default = 1048576
  net.core.wmem_default = 1048576
  net.core.netdev_max_backlog = 16384
  ```

### 1.3 Reproducible Network Impairment (`tc netem`)
- Always pair impairment injection with an explicit cleanup trap so benchmark runs never leave residual lag on the host/node:
  ```bash
  # Inject 40ms RTT component, 10ms jitter, 2% UDP packet loss
  sudo tc qdisc replace dev eth0 root netem delay 40ms 10ms loss 2%
  # Mandatory cleanup after test
  sudo tc qdisc del dev eth0 root || true
  ```

---

## 2. Layer 2 — Dual-Channel Lightweight RUDP Wire Protocol

Avoid TCP inside active matches due to **Head-of-Line (HoL) Blocking** (*Claypool & Claypool, CACM 2006*). Multiplex two logical channels over a single UDP socket (`net.UDPConn` in Go ↔ `Socket`/`UdpClient` in Unity C#):

1. **Unreliable Sequenced** (`MsgInputState`, `MsgWorldSnapshot` at `20 Hz`):
   - Drop any out-of-order packet where `incoming_seq` is older than `latest_remote_seq` (wrap-around aware `uint16`). Zero retransmission.
2. **Reliable Piggybacked ACK** (`MsgJoin`, `MsgJoinAck`, `MsgImportantAction`, `MsgMatchEnd`):
   - Every outgoing UDP packet carries the latest received `ack` (`uint16`) plus a `32-bit ack_bitfield` (`uint32`), acknowledging up to **33 recent packets in 6 bytes** without standalone ACK packets.
   - Retransmit unacknowledged reliable messages after `RTO = smoothed_rtt * 1.5` (bounded e.g. `80ms..500ms`).

### Shared Little-Endian Binary Header (15 Bytes)
| Offset | Field | Type | Size | Purpose |
|---|---|---|---|---|
| `0` | `ProtoMagicVer` | `uint8` | 1 B | Protocol magic nibble + version (`v1` vs `v2` rollout verification) |
| `1` | `MsgTypeFlags` | `uint8` | 1 B | Message type + `bit0 = Reliable` flag |
| `2..3` | `Sequence` | `uint16` | 2 B | Monotonic packet sequence number |
| `4..5` | `Ack` | `uint16` | 2 B | Latest remote sequence received |
| `6..9` | `AckBitfield` | `uint32` | 4 B | Bit $k$ set $\iff$ `Ack - 1 - k` was received |
| `10..13` | `ServerTick` | `uint32` | 4 B | Authoritative server tick (`20 TPS` = `50 ms/tick`) |
| `14` | `ChangeMask` | `uint8` | 1 B | Bitmask for snapshot delta fields (`pos`, `rot`, `vel`, `state`) |

- **MTU Invariant:** Total UDP payload MUST stay **`< 1200 bytes`** to guarantee zero IP fragmentation across WAN/VPN/CNI links.

---

## 3. Layer 3 — Bandwidth & Serialization Algorithms

1. **Fixed-Point Quantization:** Encode Unity `float32` coordinates `(x, y, z)` within world bounds $[B_{\min}, B_{\max}]$ into `int16` (`2 bytes` each, cutting coordinate size by 50%):
   $$q = \text{clamp}\left(\text{round}\left(\frac{x - B_{\min}}{B_{\max} - B_{\min}} \cdot 65535\right), 0, 65535\right)$$
2. **Snapshot Delta Bitmask (*Bernier, 2001*):** Compare entity state at `ServerTick` against the client's last acknowledged tick; clear unchanged bits in `ChangeMask` and omit unchanged fields.
3. **Tick Coalescing:** Flush pending messages once per server tick (`50 ms`) into a single UDP datagram rather than calling `sendto()` per event.
4. **Spatial Hash Grid AoI (*Boulanger et al., ACM NetGames 2006*):** For multi-entity rooms, partition the 2D arena into cells of size $C$ (`cellKey = (int(x/C), int(z/C))`, $O(1)$ lookup) and replicate only entities in the client's 9 neighboring cells, reducing broadcast scaling from $O(N^2)$ to $O(N \cdot k)$.

---

## 4. Layer 4 — Unity Demo Bridge (`demo-unity-bridge/`) & Prometheus Telemetry

### 4.1 Clean Drop-In C# Scripts (Zero Heavy Unity Assets in Repo)
- `AgonesMatchmakerClient.cs`: Calls `POST /matchmake` on `matchmaker-gateway` (returns `{ip, port, podName, serverVersion, matchId}` — **zero K8s credentials on client**).
- `LightweightRudpTransport.cs`: Non-blocking UDP socket reader/writer implementing the 15-byte binary header, RTT EWMA calculation, and packet-loss counter from `AckBitfield`.
- `EntityInterpolator.cs`: Buffers snapshots by `1–2 ticks` (`50–100 ms`) for smooth linear interpolation $P(t) = (1-\alpha)P_{t-1} + \alpha P_t$, falling back to short-horizon Dead Reckoning $\hat{P}(t) = P_t + \vec{v}_t \Delta t$ on single-packet drops, plus optional local Client-Side Prediction & Server Reconciliation.
- `DevOpsHudOverlay.cs`: On-screen NCKH live demo overlay displaying `Pod Name`, `Image Version (v1/v2)`, `Match Remaining Time`, `RTT (ms)`, `Jitter (ms)`, `Packet Loss (%)`, and `Throughput (B/s)`.

### 4.2 Server-Side Prometheus Metrics for Network Evaluation
Expose alongside Agones metrics so Grafana correlates autoscaling/scheduling with in-match network QoE:
- `gameserver_udp_packets_total{direction="rx|tx", channel="reliable|unreliable"}`
- `gameserver_udp_bytes_total{direction="rx|tx"}`
- `gameserver_client_rtt_milliseconds_bucket` (Histogram for P50/P95/P99 RTT under `Packed` vs `Distributed` and `tc netem`)
- `gameserver_tick_duration_seconds_bucket` (Detects CPU throttling jitter on Fedora nodes)
