package protocol

import (
	"bytes"
	"errors"
	"math"
	"testing"
)

func TestHeaderRoundTrip(t *testing.T) {
	h := NewHeader(MsgWorldSnapshot, false, 0xABCD, 0x1234, 0xDEADBEEF, 999, 0x0F)
	buf := make([]byte, HeaderSize)
	h.Append(buf)
	got, err := ParseHeader(buf)
	if err != nil {
		t.Fatalf("ParseHeader: %v", err)
	}
	if got != h {
		t.Fatalf("round trip mismatch: got %+v want %+v", got, h)
	}
	if got.MessageType() != MsgWorldSnapshot {
		t.Fatalf("message type mismatch: %v", got.MessageType())
	}
	if got.Reliable() {
		t.Fatal("expected unreliable packet")
	}
}

func TestHeaderReliableFlag(t *testing.T) {
	h := NewHeader(MsgJoin, true, 1, 2, 3, 4, 5)
	if !h.Reliable() {
		t.Fatal("expected reliable flag set")
	}
	if h.MessageType() != MsgJoin {
		t.Fatalf("type mismatch: %v", h.MessageType())
	}
}

func TestDecodeEnforcesMTUAndMagic(t *testing.T) {
	// Packet at exactly MaxPacketSize must be rejected (strictly less than).
	raw := make([]byte, MaxPacketSize)
	NewHeader(MsgPing, false, 0, 0, 0, 0, 0).Append(raw)
	if _, err := Decode(raw); err == nil {
		t.Fatal("expected MTU violation error")
	}
	// One byte below the limit is accepted.
	raw = make([]byte, MaxPacketSize-1)
	NewHeader(MsgPing, false, 0, 0, 0, 0, 0).Append(raw)
	pkt, err := Decode(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(pkt.Payload) != MaxPacketSize-1-HeaderSize {
		t.Fatalf("payload length mismatch: %d", len(pkt.Payload))
	}
	// Wrong magic rejected.
	raw[0] = 0x99
	if _, err := Decode(raw); err == nil {
		t.Fatal("expected magic error")
	}
	// Truncated datagram rejected.
	if _, err := Decode(make([]byte, HeaderSize-1)); err == nil {
		t.Fatal("expected length error")
	}
}

func TestPacketEncodeRejectsOversize(t *testing.T) {
	p := Packet{
		Header:  NewHeader(MsgWorldSnapshot, false, 1, 0, 0, 1, 0),
		Payload: make([]byte, MaxPacketSize), // too big with header
	}
	if _, err := p.Encode(make([]byte, MaxPacketSize+1)); err == nil {
		t.Fatal("expected oversize error")
	}
}

func TestSeqAfterWrapAround(t *testing.T) {
	if !SeqAfter(1, 65535) {
		t.Fatal("seq 1 must be after 65535 (wrap)")
	}
	if SeqAfter(65535, 1) {
		t.Fatal("seq 65535 must not be after 1")
	}
	if SeqAfter(100, 100) {
		t.Fatal("equal seqs must not be ordered")
	}
	if !SeqAfter(3, 2) {
		t.Fatal("3 must be after 2")
	}
}

func TestAckBitfield(t *testing.T) {
	var bf uint32
	ack := uint16(10)
	bf = SetAckBit(bf, ack, 9) // k=0
	bf = SetAckBit(bf, ack, 7) // k=2
	if !Acked(bf, ack, 9) || !Acked(bf, ack, 7) {
		t.Fatal("expected seqs 9 and 7 acked")
	}
	if Acked(bf, ack, 8) {
		t.Fatal("seq 8 must not be acked")
	}
	// Out-of-window seq (k >= 32) must be ignored safely.
	bf2 := SetAckBit(0, 100, 100-40)
	if bf2 != 0 {
		t.Fatal("out-of-window bit must not be set")
	}
}

func TestQuantizeDequantizeRoundTrip(t *testing.T) {
	const lo, hi = float32(-60), float32(60)
	for _, v := range []float32{-60, -30, 0, 12.34, 59.9, 60} {
		q := Quantize(v, lo, hi)
		back := Dequantize(q, lo, hi)
		// int16 grid resolution over 120 units: max error ~0.001.
		if math.Abs(float64(back-v)) > 0.002 {
			t.Fatalf("round trip error for %v: got %v (q=%d)", v, back, q)
		}
	}
	// Clamping outside bounds.
	if Quantize(-1000, lo, hi) != Quantize(lo, lo, hi) {
		t.Fatal("lower clamp mismatch")
	}
	if Quantize(1000, lo, hi) != Quantize(hi, lo, hi) {
		t.Fatal("upper clamp mismatch")
	}
	// NaN must not panic and yields 0.
	if Quantize(float32(math.NaN()), lo, hi) != 0 {
		t.Fatal("NaN must quantize to 0")
	}
}

func TestInputStatePayloadCodec(t *testing.T) {
	in := InputStatePayload{ClientTick: 77, DirX: 0.5, DirY: -1.25, Yaw: 91.5, PosX: -12.5, PosZ: 33.25}
	buf := make([]byte, InputStateSize)
	if err := in.Marshal(buf); err != nil {
		t.Fatal(err)
	}
	got, err := UnmarshalInputState(buf)
	if err != nil {
		t.Fatal(err)
	}
	if got != in {
		t.Fatalf("mismatch: %+v vs %+v", got, in)
	}
	// Wrong size rejected.
	if _, err := UnmarshalInputState(buf[:InputStateSize-1]); err == nil {
		t.Fatal("expected schema error")
	}
}

func TestImportantActionPayloadCodec(t *testing.T) {
	a := ImportantActionPayload{ActionType: ActionDash, TargetX: 1.5, TargetZ: -2.5, ClientTick: 9}
	buf := make([]byte, ImportantActionSize)
	if err := a.Marshal(buf); err != nil {
		t.Fatal(err)
	}
	got, err := UnmarshalImportantAction(buf)
	if err != nil {
		t.Fatal(err)
	}
	if got != a {
		t.Fatalf("mismatch: %+v vs %+v", got, a)
	}
}

func TestJoinAckAndReconcileCodecs(t *testing.T) {
	ja := JoinAckPayload{PlayerID: 42, RoomID: 3, Team: 1, ServerTick: 800}
	buf := make([]byte, JoinAckSize)
	if err := ja.Marshal(buf); err != nil {
		t.Fatal(err)
	}
	gotJA, err := UnmarshalJoinAck(buf)
	if err != nil || gotJA != ja {
		t.Fatalf("join ack mismatch: %+v %+v %v", gotJA, ja, err)
	}
	rc := ReconcilePayload{ServerTick: 801, ProcessedSeq: 55, PosX: 1.5, PosZ: -2.5, Yaw: 180}
	rbuf := make([]byte, ReconcileSize)
	if err := rc.Marshal(rbuf); err != nil {
		t.Fatal(err)
	}
	gotRC, err := UnmarshalReconcile(rbuf)
	if err != nil || gotRC != rc {
		t.Fatalf("reconcile mismatch: %+v %+v %v", gotRC, rc, err)
	}
}

func TestEntitySnapshotCodec(t *testing.T) {
	e := EntitySnapshot{ID: 7, Team: 1, Flags: EntityFlagAlive | EntityFlagDashing, Health: 87, PosX: 1234, PosZ: -5678, VelX: 300, Yaw: 9000}
	buf := make([]byte, EntitySnapshotSize)
	if err := e.Marshal(buf); err != nil {
		t.Fatal(err)
	}
	got, err := UnmarshalEntity(buf)
	if err != nil {
		t.Fatal(err)
	}
	if got != e {
		t.Fatalf("mismatch: %+v vs %+v", got, e)
	}
	if !bytes.Equal(buf, func() []byte {
		b := make([]byte, EntitySnapshotSize)
		_ = e.Marshal(b)
		return b
	}()) {
		t.Fatal("non-deterministic encoding")
	}
}

func TestDecodeRejectsMsgInvalidZero(t *testing.T) {
	raw := make([]byte, HeaderSize+4)
	h := NewHeader(MsgInvalid, false, 1, 0, 0, 0, 0)
	h.Append(raw)
	if _, err := Decode(raw); err == nil {
		t.Fatal("expected ErrBadType for MsgInvalid (0)")
	} else if !errors.Is(err, ErrBadType) {
		t.Fatalf("expected ErrBadType, got %v", err)
	}
	NewHeader(MsgPing, false, 1, 0, 0, 0, 0).Append(raw)
	if _, err := Decode(raw); err != nil {
		t.Fatalf("valid MsgPing rejected: %v", err)
	}
}
