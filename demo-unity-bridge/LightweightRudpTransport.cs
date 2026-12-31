// Lightweight binary UDP transport matching gameserver/internal/protocol (15-byte little-endian header, < 1200B MTU).
using System;
using System.Net;
using System.Net.Sockets;
using UnityEngine;

namespace StatefulGS.DemoBridge
{
    public struct RudpHeader
    {
        public const int HeaderSize = 15;
        public const int MaxPacketSize = 1200;
        public const byte MagicV1 = 0x31;

        public byte Magic;
        public byte TypeFlags;
        public ushort Sequence;
        public ushort Ack;
        public uint AckBitfield;
        public uint ServerTick;
        public byte ChangeMask;

        public void WriteTo(byte[] dst)
        {
            dst[0] = Magic;
            dst[1] = TypeFlags;
            BitConverter.GetBytes(Sequence).CopyTo(dst, 2);
            BitConverter.GetBytes(Ack).CopyTo(dst, 4);
            BitConverter.GetBytes(AckBitfield).CopyTo(dst, 6);
            BitConverter.GetBytes(ServerTick).CopyTo(dst, 10);
            dst[14] = ChangeMask;
        }

        public static bool TryRead(byte[] src, int len, out RudpHeader h)
        {
            h = default;
            if (len < HeaderSize || len >= MaxPacketSize || src[0] != MagicV1)
                return false;
            byte msgType = (byte)(src[1] >> 1);
            if (msgType == 0 || msgType > 9) return false; // Match TC01 fix: reject MsgInvalid(0)
            h.Magic = src[0];
            h.TypeFlags = src[1];
            h.Sequence = BitConverter.ToUInt16(src, 2);
            h.Ack = BitConverter.ToUInt16(src, 4);
            h.AckBitfield = BitConverter.ToUInt32(src, 6);
            h.ServerTick = BitConverter.ToUInt32(src, 10);
            h.ChangeMask = src[14];
            return true;
        }
    }

    public class LightweightRudpTransport : MonoBehaviour
    {
        private UdpClient _client;
        private ushort _localSeq;
        private ushort _remoteAck;
        private uint _ackBitfield;

        public float SmoothedRttMs { get; private set; }
        public float JitterMs { get; private set; }
        public float BytesPerSec { get; private set; }

        public void Connect(string host, int port)
        {
            _client = new UdpClient();
            _client.Connect(new IPEndPoint(IPAddress.Parse(host), port));
        }

        public void SendPacket(byte msgType, bool reliable, uint serverTick, byte[] payload)
        {
            int total = RudpHeader.HeaderSize + (payload?.Length ?? 0);
            if (_client == null || total >= RudpHeader.MaxPacketSize) return;
            var buf = new byte[total];
            var hdr = new RudpHeader
            {
                Magic = RudpHeader.MagicV1,
                TypeFlags = (byte)(((msgType & 0x7F) << 1) | (reliable ? 1 : 0)),
                Sequence = ++_localSeq,
                Ack = _remoteAck,
                AckBitfield = _ackBitfield,
                ServerTick = serverTick,
                ChangeMask = 0xFF
            };
            hdr.WriteTo(buf);
            if (payload != null && payload.Length > 0)
                Array.Copy(payload, 0, buf, RudpHeader.HeaderSize, payload.Length);
            _client.Send(buf, buf.Length);
            BytesPerSec = Mathf.Lerp(BytesPerSec, buf.Length * 20f, 0.1f);
        }

        public void RecordRttSample(float sampleMs)
        {
            float delta = Mathf.Abs(sampleMs - SmoothedRttMs);
            JitterMs = Mathf.Lerp(JitterMs, delta, 0.125f);
            SmoothedRttMs = Mathf.Lerp(SmoothedRttMs, sampleMs, 0.125f);
        }

        private void OnDestroy()
        {
            _client?.Close();
        }
    }
}
