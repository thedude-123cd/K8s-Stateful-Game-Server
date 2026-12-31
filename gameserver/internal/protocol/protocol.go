// Package protocol implements the shared little-endian binary wire format for the
// multi-room 2v2 game server (Phase 2).
//
// Wire layout (15-byte header, all integers little-endian):
//
//	offset 0      : ProtoMagicVer  uint8   - magic nibble + protocol version
//	offset 1      : MsgTypeFlags   uint8   - bits 7..1 = message type, bit0 = reliable flag
//	offset 2..3   : Sequence       uint16  - monotonic packet sequence number
//	offset 4..5   : Ack            uint16  - latest remote sequence received
//	offset 6..9   : AckBitfield    uint32  - bit k set iff (Ack - 1 - k) was received
//	offset 10..13 : ServerTick     uint32  - authoritative server tick (20 TPS = 50 ms)
//	offset 14     : ChangeMask     uint8   - bitmask for snapshot delta fields
//
// MTU invariant: every encoded packet MUST stay strictly below 1200 bytes to
// guarantee zero IP fragmentation across WAN/VPN/CNI links.
package protocol

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

const (
	// HeaderSize is the fixed size of the shared binary header in bytes.
	HeaderSize = 15
	// MaxPacketSize is the exclusive upper bound for any encoded UDP packet.
	MaxPacketSize = 1200
	// MagicV1 identifies protocol version 1 (used for v1/v2 rollout verification).
	MagicV1 uint8 = 0x31
)

// MessageType enumerates application-layer message types (7 bits).
type MessageType uint8

const (
	MsgInvalid MessageType = iota
	MsgJoin
	MsgJoinAck
	MsgInputState
	MsgWorldSnapshot
	MsgImportantAction
	MsgServerReconcile
	MsgMatchEnd
	MsgPing
	MsgPong
)

func (m MessageType) String() string {
	switch m {
	case MsgJoin:
		return "join"
	case MsgJoinAck:
		return "join_ack"
	case MsgInputState:
		return "input_state"
	case MsgWorldSnapshot:
		return "world_snapshot"
	case MsgImportantAction:
		return "important_action"
	case MsgServerReconcile:
		return "server_reconcile"
	case MsgMatchEnd:
		return "match_end"
	case MsgPing:
		return "ping"
	case MsgPong:
		return "pong"
	default:
		return "invalid"
	}
}

var (
	// ErrBadLength is returned when a datagram is too short or violates the MTU bound.
	ErrBadLength = errors.New("protocol: packet length out of bounds")
	// ErrBadMagic is returned when the protocol magic/version byte does not match.
	ErrBadMagic = errors.New("protocol: unknown protocol magic/version")
	// ErrBadType is returned for unknown or reserved message types.
	ErrBadType = errors.New("protocol: unknown message type")
)

// Header is the decoded 15-byte shared binary header.
type Header struct {
	Magic       uint8
	TypeFlags   uint8
	Sequence    uint16
	Ack         uint16
	AckBitfield uint32
	ServerTick  uint32
	ChangeMask  uint8
}

// NewHeader builds a header for the given message type and reliability flag.
func NewHeader(mt MessageType, reliable bool, seq, ack uint16, ackBitfield uint32, tick uint32, changeMask uint8) Header {
	flags := uint8(mt&0x7F) << 1
	if reliable {
		flags |= 1
	}
	return Header{
		Magic:       MagicV1,
		TypeFlags:   flags,
		Sequence:    seq,
		Ack:         ack,
		AckBitfield: ackBitfield,
		ServerTick:  tick,
		ChangeMask:  changeMask,
	}
}

// MessageType extracts the message type from the type/flags byte.
func (h Header) MessageType() MessageType { return MessageType(h.TypeFlags >> 1) }

// Reliable reports whether the packet belongs to the reliable channel.
func (h Header) Reliable() bool { return h.TypeFlags&0x01 != 0 }

// Append writes the header into dst (which must have at least HeaderSize bytes).
func (h Header) Append(dst []byte) {
	dst[0] = h.Magic
	dst[1] = h.TypeFlags
	binary.LittleEndian.PutUint16(dst[2:4], h.Sequence)
	binary.LittleEndian.PutUint16(dst[4:6], h.Ack)
	binary.LittleEndian.PutUint32(dst[6:10], h.AckBitfield)
	binary.LittleEndian.PutUint32(dst[10:14], h.ServerTick)
	dst[14] = h.ChangeMask
}

// ParseHeader decodes a header from the first HeaderSize bytes of buf.
func ParseHeader(buf []byte) (Header, error) {
	if len(buf) < HeaderSize {
		return Header{}, ErrBadLength
	}
	h := Header{
		Magic:       buf[0],
		TypeFlags:   buf[1],
		Sequence:    binary.LittleEndian.Uint16(buf[2:4]),
		Ack:         binary.LittleEndian.Uint16(buf[4:6]),
		AckBitfield: binary.LittleEndian.Uint32(buf[6:10]),
		ServerTick:  binary.LittleEndian.Uint32(buf[10:14]),
		ChangeMask:  buf[14],
	}
	if h.Magic != MagicV1 {
		return h, ErrBadMagic
	}
	if h.MessageType() == MsgInvalid || h.MessageType() > MsgPong {
		return h, ErrBadType
	}
	return h, nil
}

// Packet is a fully decoded datagram: header plus payload.
type Packet struct {
	Header  Header
	Payload []byte
}

// Decode validates and decodes a raw UDP datagram. It enforces the MTU bound
// (strictly < MaxPacketSize bytes), the magic byte, and the known message types.
func Decode(raw []byte) (*Packet, error) {
	if len(raw) < HeaderSize || len(raw) >= MaxPacketSize {
		return nil, fmt.Errorf("%w: got %d bytes", ErrBadLength, len(raw))
	}
	h, err := ParseHeader(raw)
	if err != nil {
		return nil, err
	}
	payload := make([]byte, len(raw)-HeaderSize)
	copy(payload, raw[HeaderSize:])
	return &Packet{Header: h, Payload: payload}, nil
}

// Encode serializes the packet into dst, returning the number of bytes written.
// It fails if the resulting packet would violate the MTU invariant.
func (p *Packet) Encode(dst []byte) (int, error) {
	total := HeaderSize + len(p.Payload)
	if total >= MaxPacketSize {
		return 0, fmt.Errorf("%w: encoded packet is %d bytes", ErrBadLength, total)
	}
	if len(dst) < total {
		return 0, fmt.Errorf("%w: destination buffer too small (%d < %d)", ErrBadLength, len(dst), total)
	}
	p.Header.Append(dst)
	copy(dst[HeaderSize:], p.Payload)
	return total, nil
}

// SeqAfter reports whether sequence a is newer than sequence b under uint16
// wrap-around arithmetic (RFC 1982 serial number semantics).
func SeqAfter(a, b uint16) bool { return int16(a-b) > 0 }

// SetAckBit marks in bitfield that sequence seq was received, relative to the
// latest acknowledged sequence ack. Bit k is set iff ack-1-k was received.
func SetAckBit(bitfield uint32, ack, seq uint16) uint32 {
	k := ack - 1 - seq
	if k < 32 {
		return bitfield | (1 << k)
	}
	return bitfield
}

// Acked reports whether the bitfield indicates seq was acknowledged relative to ack.
func Acked(bitfield uint32, ack, seq uint16) bool {
	k := ack - 1 - seq
	return k < 32 && bitfield&(1<<k) != 0
}

// Quantize maps a float value in [min, max] onto the int16 fixed-point grid:
//
//	q = clamp(round((v - min) / (max - min) * 65535), 0, 65535)
//
// The resulting uint16 bit pattern is stored in an int16 (2 bytes), cutting
// coordinate size by 50% versus float32.
func Quantize(v, min, max float32) int16 {
	if math.IsNaN(float64(v)) || max <= min {
		return 0
	}
	norm := (v - min) / (max - min)
	if norm < 0 {
		norm = 0
	} else if norm > 1 {
		norm = 1
	}
	q := uint16(math.Round(float64(norm) * 65535))
	return int16(q)
}

// Dequantize reverses Quantize, mapping the int16 grid value back to [min, max].
func Dequantize(q int16, min, max float32) float32 {
	norm := float32(uint16(q)) / 65535
	return min + norm*(max-min)
}
