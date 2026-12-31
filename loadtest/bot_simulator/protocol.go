package main

import (
	"encoding/binary"
	"hash/crc32"
	"math"
	"time"
)

const (
	ProtocolVersion   = 1
	MaxPacketSize     = 1200
	TickRateHz        = 20
	TickIntervalMs    = 50
	JoinTokenSize     = 32
	MaxPlayersPerRoom = 4
	MaxRoomsPerPod    = 6
)

type OpCode uint8

const (
	OpClientHello     OpCode = 0x01
	OpServerWelcome   OpCode = 0x02
	OpClientInput     OpCode = 0x03
	OpServerSnapshot  OpCode = 0x04
	OpServerReconcile OpCode = 0x05
	OpClientAck       OpCode = 0x06
	OpCheatStrike     OpCode = 0x07
	OpRoomEvent       OpCode = 0x08
	OpHeartbeat       OpCode = 0x09
	OpError           OpCode = 0xFF
)

type InputFlags uint16

const (
	InputMoveUp    InputFlags = 1 << 0
	InputMoveDown  InputFlags = 1 << 1
	InputMoveLeft  InputFlags = 1 << 2
	InputMoveRight InputFlags = 1 << 3
	InputJump      InputFlags = 1 << 4
	InputAttack    InputFlags = 1 << 5
	InputDash      InputFlags = 1 << 6
	InputReload    InputFlags = 1 << 7
)

type PacketHeader struct {
	Magic       uint32
	Version     uint8
	OpCode      OpCode
	Flags       uint8
	SequenceNum uint32
	Timestamp   uint64
	PayloadLen  uint16
	CRC32       uint32
}

type ClientHelloPayload struct {
	JoinToken [JoinTokenSize]byte
	PlayerID  uint64
	RoomID    uint32
	ClientVer uint32
}

type ServerWelcomePayload struct {
	AssignedPlayerIndex uint8
	RoomTickRate        uint8
	ServerTime          uint64
	MaxPlayers          uint8
	CurrentPlayers      uint8
	RoomState           uint8
}

type ClientInputPayload struct {
	SequenceNum   uint32
	Tick          uint32
	PositionX     float32
	PositionY     float32
	PositionZ     float32
	VelocityX     float32
	VelocityY     float32
	VelocityZ     float32
	Rotation      float32
	InputFlags    InputFlags
	AbilityID     uint8
	Mana          float32
	CooldownMask  uint32
	ClientAckTick uint32
}

type ServerSnapshotPayload struct {
	ServerTick     uint32
	NumEntities    uint8
	Entities       [MaxPlayersPerRoom]EntityState
	Projectiles    [16]ProjectileState
	NumProjectiles uint8
	Events         [8]RoomEvent
	NumEvents      uint8
}

type EntityState struct {
	PlayerIndex uint8
	EntityID    uint32
	PositionX   float32
	PositionY   float32
	PositionZ   float32
	VelocityX   float32
	VelocityY   float32
	VelocityZ   float32
	Rotation    float32
	Health      float32
	Mana        float32
	IsAlive     bool
	Team        uint8
	Flags       uint8
}

type ProjectileState struct {
	ProjectileID uint32
	OwnerIndex   uint8
	PositionX    float32
	PositionY    float32
	PositionZ    float32
	VelocityX    float32
	VelocityY    float32
	VelocityZ    float32
	Damage       float32
	RemainingTTL float32
}

type RoomEvent struct {
	EventType   uint8
	PlayerIndex uint8
	TargetIndex uint8
	Value       float32
	Timestamp   uint64
}

type ServerReconcilePayload struct {
	CorrectedTick uint32
	PositionX     float32
	PositionY     float32
	PositionZ     float32
	VelocityX     float32
	VelocityY     float32
	VelocityZ     float32
	Reason        uint8
	StrikePoints  uint8
}

type CheatStrikePayload struct {
	TotalStrikes   uint8
	StrikeReason   uint8
	DecayedStrikes float32
	IsBanned       bool
	BanDurationSec uint32
}

type ErrorPayload struct {
	ErrorCode uint16
	Message   [64]byte
}

func EncodePacket(opCode OpCode, seqNum uint32, payload []byte) []byte {
	h := PacketHeader{
		Magic:       0x47534D50,
		Version:     ProtocolVersion,
		OpCode:      opCode,
		Flags:       0,
		SequenceNum: seqNum,
		Timestamp:   uint64(time.Now().UnixMilli()),
		PayloadLen:  uint16(len(payload)),
	}
	h.CRC32 = crc32.ChecksumIEEE(payload)

	buf := make([]byte, 28+len(payload))
	binary.LittleEndian.PutUint32(buf[0:4], h.Magic)
	buf[4] = h.Version
	buf[5] = byte(h.OpCode)
	buf[6] = h.Flags
	buf[7] = 0
	binary.LittleEndian.PutUint32(buf[8:12], h.SequenceNum)
	binary.LittleEndian.PutUint64(buf[12:20], h.Timestamp)
	binary.LittleEndian.PutUint16(buf[20:22], h.PayloadLen)
	buf[22] = 0
	buf[23] = 0
	binary.LittleEndian.PutUint32(buf[24:28], h.CRC32)
	copy(buf[28:], payload)
	return buf
}

func DecodeHeader(data []byte) (PacketHeader, []byte, error) {
	if len(data) < 28 {
		return PacketHeader{}, nil, ErrPacketTooSmall
	}
	h := PacketHeader{
		Magic:       binary.LittleEndian.Uint32(data[0:4]),
		Version:     data[4],
		OpCode:      OpCode(data[5]),
		Flags:       data[6],
		SequenceNum: binary.LittleEndian.Uint32(data[8:12]),
		Timestamp:   binary.LittleEndian.Uint64(data[12:20]),
		PayloadLen:  binary.LittleEndian.Uint16(data[20:22]),
		CRC32:       binary.LittleEndian.Uint32(data[24:28]),
	}
	if h.Magic != 0x47534D50 {
		return PacketHeader{}, nil, ErrInvalidMagic
	}
	if len(data) < 28+int(h.PayloadLen) {
		return PacketHeader{}, nil, ErrPacketTooSmall
	}
	payload := data[28 : 28+h.PayloadLen]
	if crc32.ChecksumIEEE(payload) != h.CRC32 {
		return PacketHeader{}, nil, ErrCRC32Mismatch
	}
	return h, payload, nil
}

func EncodeClientHello(token [JoinTokenSize]byte, playerID uint64, roomID uint32) []byte {
	buf := make([]byte, JoinTokenSize+8+4+4)
	copy(buf[0:JoinTokenSize], token[:])
	binary.LittleEndian.PutUint64(buf[JoinTokenSize:JoinTokenSize+8], playerID)
	binary.LittleEndian.PutUint32(buf[JoinTokenSize+8:JoinTokenSize+12], roomID)
	binary.LittleEndian.PutUint32(buf[JoinTokenSize+12:JoinTokenSize+16], 1)
	return buf
}

func EncodeClientInput(input ClientInputPayload) []byte {
	buf := make([]byte, 60)
	offset := 0
	binary.LittleEndian.PutUint32(buf[offset:offset+4], input.SequenceNum)
	offset += 4
	binary.LittleEndian.PutUint32(buf[offset:offset+4], input.Tick)
	offset += 4
	binary.LittleEndian.PutUint32(buf[offset:offset+4], math.Float32bits(input.PositionX))
	offset += 4
	binary.LittleEndian.PutUint32(buf[offset:offset+4], math.Float32bits(input.PositionY))
	offset += 4
	binary.LittleEndian.PutUint32(buf[offset:offset+4], math.Float32bits(input.PositionZ))
	offset += 4
	binary.LittleEndian.PutUint32(buf[offset:offset+4], math.Float32bits(input.VelocityX))
	offset += 4
	binary.LittleEndian.PutUint32(buf[offset:offset+4], math.Float32bits(input.VelocityY))
	offset += 4
	binary.LittleEndian.PutUint32(buf[offset:offset+4], math.Float32bits(input.VelocityZ))
	offset += 4
	binary.LittleEndian.PutUint32(buf[offset:offset+4], math.Float32bits(input.Rotation))
	offset += 4
	binary.LittleEndian.PutUint16(buf[offset:offset+2], uint16(input.InputFlags))
	offset += 2
	buf[offset] = input.AbilityID
	offset += 1
	buf[offset] = 0
	buf[offset+1] = 0
	offset += 3
	binary.LittleEndian.PutUint32(buf[offset:offset+4], math.Float32bits(input.Mana))
	offset += 4
	binary.LittleEndian.PutUint32(buf[offset:offset+4], input.CooldownMask)
	offset += 4
	binary.LittleEndian.PutUint32(buf[offset:offset+4], input.ClientAckTick)
	return buf
}

func DecodeServerWelcome(data []byte) (ServerWelcomePayload, error) {
	if len(data) < 13 {
		return ServerWelcomePayload{}, ErrPacketTooSmall
	}
	return ServerWelcomePayload{
		AssignedPlayerIndex: data[0],
		RoomTickRate:        data[1],
		ServerTime:          binary.LittleEndian.Uint64(data[2:10]),
		MaxPlayers:          data[10],
		CurrentPlayers:      data[11],
		RoomState:           data[12],
	}, nil
}

var (
	ErrPacketTooSmall = &ProtocolError{Code: 1, Msg: "packet too small"}
	ErrInvalidMagic   = &ProtocolError{Code: 2, Msg: "invalid magic"}
	ErrCRC32Mismatch  = &ProtocolError{Code: 3, Msg: "crc32 mismatch"}
	ErrInvalidOpCode  = &ProtocolError{Code: 4, Msg: "invalid opcode"}
)

type ProtocolError struct {
	Code int
	Msg  string
}

func (e *ProtocolError) Error() string { return e.Msg }
