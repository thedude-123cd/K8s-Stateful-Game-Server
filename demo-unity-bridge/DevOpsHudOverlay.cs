// On-screen NCKH live demo HUD displaying Pod metadata, TLS/protocol version, RTT, Jitter, and throughput.
using UnityEngine;

namespace StatefulGS.DemoBridge
{
    public class DevOpsHudOverlay : MonoBehaviour
    {
        public LightweightRudpTransport transport;
        public string podName = "multiroom-arena-2v2-pending";
        public string serverVersion = "v1";
        public string roomId = "room-01";
        public float packetLossPct = 0f;

        private void OnGUI()
        {
            float rtt = transport != null ? transport.SmoothedRttMs : 0f;
            float jit = transport != null ? transport.JitterMs : 0f;
            float bps = transport != null ? transport.BytesPerSec : 0f;

            GUI.Box(new Rect(12, 12, 340, 130), "Stateful GameServer K8s — Live Demo HUD");
            GUI.Label(new Rect(22, 36, 320, 20), $"Pod: {podName} ({serverVersion})");
            GUI.Label(new Rect(22, 56, 320, 20), $"Room: {roomId} | Tick: 20 Hz Binary UDP");
            GUI.Label(new Rect(22, 76, 320, 20), $"RTT: {rtt:F1} ms | Jitter: {jit:F1} ms");
            GUI.Label(new Rect(22, 96, 320, 20), $"Loss: {packetLossPct:F2}% | TX: {bps:F0} B/s");
            GUI.Label(new Rect(22, 116, 320, 20), "Auth: Nakama TLS 1.3 + HMAC JoinToken");
        }
    }
}
