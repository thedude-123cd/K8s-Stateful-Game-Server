package protocol

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// ErrBadPayload is returned when a payload does not match its message schema.
var ErrBadPayload = errors.New("protocol: payload schema mismatch")

// InputStatePayload is the client -> server 20 Hz movement input (unreliable).
//
//	0..3   : ClientTick uint32 - client-side prediction tick
//	4..7   : DirX       float32
//	8..11  : DirY       float32
//	12..15 : Yaw        float32 (degrees)
//	16..19 : PosX       float32 (client-predicted position, for reconciliation)
//	20..23 : PosZ       float32
const InputStateSize = 24

// InputStatePayload carries desired movement direction, yaw and the
// client-predicted position used for OpServerReconcile divergence checks.
type InputStatePayload struct {
	ClientTick uint32
	DirX       float32
	DirY       float32
	Yaw        float32
	PosX       float32
	PosZ       float32
}

// Marshal serializes the input state into exactly InputStateSize bytes.
func (in InputStatePayload) Marshal(dst []byte) error {
	if len(dst) < InputStateSize {
		return fmt.Errorf("%w: input state needs %d bytes, got %d", ErrBadPayload, InputStateSize, len(dst))
	}
	binary.LittleEndian.PutUint32(dst[0:4], in.ClientTick)
	binary.LittleEndian.PutUint32(dst[4:8], math.Float32bits(in.DirX))
	binary.LittleEndian.PutUint32(dst[8:12], math.Float32bits(in.DirY))
	binary.LittleEndian.PutUint32(dst[12:16], math.Float32bits(in.Yaw))
	binary.LittleEndian.PutUint32(dst[16:20], math.Float32bits(in.PosX))
	binary.LittleEndian.PutUint32(dst[20:24], math.Float32bits(in.PosZ))
	return nil
}

// UnmarshalInputState decodes an input state payload, enforcing the exact schema size.
func UnmarshalInputState(b []byte) (InputStatePayload, error) {
	var in InputStatePayload
	if len(b) != InputStateSize {
		return in, fmt.Errorf("%w: input state is %d bytes, want %d", ErrBadPayload, len(b), InputStateSize)
	}
	in.ClientTick = binary.LittleEndian.Uint32(b[0:4])
	in.DirX = math.Float32frombits(binary.LittleEndian.Uint32(b[4:8]))
	in.DirY = math.Float32frombits(binary.LittleEndian.Uint32(b[8:12]))
	in.Yaw = math.Float32frombits(binary.LittleEndian.Uint32(b[12:16]))
	in.PosX = math.Float32frombits(binary.LittleEndian.Uint32(b[16:20]))
	in.PosZ = math.Float32frombits(binary.LittleEndian.Uint32(b[20:24]))
	return in, nil
}

// ImportantActionType enumerates authoritative player actions.
type ImportantActionType uint8

const (
	ActionInvalid ImportantActionType = iota
	ActionDash
	ActionFire
)

// ImportantActionPayload is a reliable client -> server action request.
// The server remains authoritative: cooldowns, mana and geometry are validated
// server-side before the action is applied.
//
//	0    : ActionType uint8
//	1..4 : TargetX    float32
//	5..8 : TargetZ    float32
//	9..12: ClientTick uint32
const ImportantActionSize = 13

// ImportantActionPayload describes a dash or fire request with an optional target point.
type ImportantActionPayload struct {
	ActionType ImportantActionType
	TargetX    float32
	TargetZ    float32
	ClientTick uint32
}

// Marshal serializes the action payload.
func (a ImportantActionPayload) Marshal(dst []byte) error {
	if len(dst) < ImportantActionSize {
		return fmt.Errorf("%w: action needs %d bytes, got %d", ErrBadPayload, ImportantActionSize, len(dst))
	}
	dst[0] = byte(a.ActionType)
	binary.LittleEndian.PutUint32(dst[1:5], math.Float32bits(a.TargetX))
	binary.LittleEndian.PutUint32(dst[5:9], math.Float32bits(a.TargetZ))
	binary.LittleEndian.PutUint32(dst[9:13], a.ClientTick)
	return nil
}

// UnmarshalImportantAction decodes an action payload, enforcing schema size.
func UnmarshalImportantAction(b []byte) (ImportantActionPayload, error) {
	var a ImportantActionPayload
	if len(b) != ImportantActionSize {
		return a, fmt.Errorf("%w: action is %d bytes, want %d", ErrBadPayload, len(b), ImportantActionSize)
	}
	a.ActionType = ImportantActionType(b[0])
	a.TargetX = math.Float32frombits(binary.LittleEndian.Uint32(b[1:5]))
	a.TargetZ = math.Float32frombits(binary.LittleEndian.Uint32(b[5:9]))
	a.ClientTick = binary.LittleEndian.Uint32(b[9:13])
	return a, nil
}

// JoinAckPayload is the reliable server -> client join confirmation.
//
//	0..3  : PlayerID uint32
//	4..5  : RoomID   uint16
//	6     : Team     uint8
//	7..10 : ServerTick uint32
const JoinAckSize = 11

// JoinAckPayload confirms a successful join and assigns player/room/team.
type JoinAckPayload struct {
	PlayerID   uint32
	RoomID     uint16
	Team       uint8
	ServerTick uint32
}

// Marshal serializes the join acknowledgement.
func (j JoinAckPayload) Marshal(dst []byte) error {
	if len(dst) < JoinAckSize {
		return fmt.Errorf("%w: join ack needs %d bytes, got %d", ErrBadPayload, JoinAckSize, len(dst))
	}
	binary.LittleEndian.PutUint32(dst[0:4], j.PlayerID)
	binary.LittleEndian.PutUint16(dst[4:6], j.RoomID)
	dst[6] = j.Team
	binary.LittleEndian.PutUint32(dst[7:11], j.ServerTick)
	return nil
}

// UnmarshalJoinAck decodes a join acknowledgement.
func UnmarshalJoinAck(b []byte) (JoinAckPayload, error) {
	var j JoinAckPayload
	if len(b) != JoinAckSize {
		return j, fmt.Errorf("%w: join ack is %d bytes, want %d", ErrBadPayload, len(b), JoinAckSize)
	}
	j.PlayerID = binary.LittleEndian.Uint32(b[0:4])
	j.RoomID = binary.LittleEndian.Uint16(b[4:6])
	j.Team = b[6]
	j.ServerTick = binary.LittleEndian.Uint32(b[7:11])
	return j, nil
}

// ReconcilePayload is the reliable server -> client OpServerReconcile message
// (Bernier 2001 server reconciliation): it carries the authoritative player
// state the client must snap/blend toward after a divergence or rejected input.
//
//	0..3  : ServerTick   uint32
//	4..5  : ProcessedSeq uint16 - last accepted client packet sequence
//	6..9  : PosX         float32
//	10..13: PosZ         float32
//	14..17: Yaw          float32
const ReconcileSize = 18

// ReconcilePayload carries authoritative position/yaw for client reconciliation.
type ReconcilePayload struct {
	ServerTick   uint32
	ProcessedSeq uint16
	PosX         float32
	PosZ         float32
	Yaw          float32
}

// Marshal serializes the reconcile message.
func (r ReconcilePayload) Marshal(dst []byte) error {
	if len(dst) < ReconcileSize {
		return fmt.Errorf("%w: reconcile needs %d bytes, got %d", ErrBadPayload, ReconcileSize, len(dst))
	}
	binary.LittleEndian.PutUint32(dst[0:4], r.ServerTick)
	binary.LittleEndian.PutUint16(dst[4:6], r.ProcessedSeq)
	binary.LittleEndian.PutUint32(dst[6:10], math.Float32bits(r.PosX))
	binary.LittleEndian.PutUint32(dst[10:14], math.Float32bits(r.PosZ))
	binary.LittleEndian.PutUint32(dst[14:18], math.Float32bits(r.Yaw))
	return nil
}

// UnmarshalReconcile decodes a reconcile message.
func UnmarshalReconcile(b []byte) (ReconcilePayload, error) {
	var r ReconcilePayload
	if len(b) != ReconcileSize {
		return r, fmt.Errorf("%w: reconcile is %d bytes, want %d", ErrBadPayload, len(b), ReconcileSize)
	}
	r.ServerTick = binary.LittleEndian.Uint32(b[0:4])
	r.ProcessedSeq = binary.LittleEndian.Uint16(b[4:6])
	r.PosX = math.Float32frombits(binary.LittleEndian.Uint32(b[6:10]))
	r.PosZ = math.Float32frombits(binary.LittleEndian.Uint32(b[10:14]))
	r.Yaw = math.Float32frombits(binary.LittleEndian.Uint32(b[14:18]))
	return r, nil
}

// EntityFlags carries per-entity snapshot bits.
const (
	EntityFlagAlive   uint8 = 1 << 0
	EntityFlagDashing uint8 = 1 << 1
	EntityFlagFiring  uint8 = 1 << 2
)

// EntitySnapshotSize is the fixed size of one encoded entity inside a snapshot.
//
//	0..3  : ID      uint32
//	4     : Team    uint8
//	5     : Flags   uint8
//	6     : Health  uint8 (0..100)
//	7..8  : PosX    int16 fixed-point
//	9..10 : PosZ    int16 fixed-point
//	11..12: VelX    int16 fixed-point (velocity packed as +/- speed)
//	13..14: Yaw     uint16 (degrees * 100)
const EntitySnapshotSize = 15

// EntitySnapshot is one quantized entity entry in a world snapshot.
type EntitySnapshot struct {
	ID     uint32
	Team   uint8
	Flags  uint8
	Health uint8
	PosX   int16
	PosZ   int16
	VelX   int16
	Yaw    uint16
}

// Marshal appends one entity snapshot entry to dst.
func (e EntitySnapshot) Marshal(dst []byte) error {
	if len(dst) < EntitySnapshotSize {
		return fmt.Errorf("%w: entity snapshot needs %d bytes, got %d", ErrBadPayload, EntitySnapshotSize, len(dst))
	}
	binary.LittleEndian.PutUint32(dst[0:4], e.ID)
	dst[4] = e.Team
	dst[5] = e.Flags
	dst[6] = e.Health
	binary.LittleEndian.PutUint16(dst[7:9], uint16(e.PosX))
	binary.LittleEndian.PutUint16(dst[9:11], uint16(e.PosZ))
	binary.LittleEndian.PutUint16(dst[11:13], uint16(e.VelX))
	binary.LittleEndian.PutUint16(dst[13:15], e.Yaw)
	return nil
}

// UnmarshalEntity decodes one entity snapshot entry from src.
func UnmarshalEntity(src []byte) (EntitySnapshot, error) {
	var e EntitySnapshot
	if len(src) < EntitySnapshotSize {
		return e, fmt.Errorf("%w: entity snapshot is %d bytes, want %d", ErrBadPayload, len(src), EntitySnapshotSize)
	}
	e.ID = binary.LittleEndian.Uint32(src[0:4])
	e.Team = src[4]
	e.Flags = src[5]
	e.Health = src[6]
	e.PosX = int16(binary.LittleEndian.Uint16(src[7:9]))
	e.PosZ = int16(binary.LittleEndian.Uint16(src[9:11]))
	e.VelX = int16(binary.LittleEndian.Uint16(src[11:13]))
	e.Yaw = binary.LittleEndian.Uint16(src[13:15])
	return e, nil
}
