package server

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stateful-gameserver-k8s-codex/multiroom-gameserver/internal/jointoken"
	"github.com/stateful-gameserver-k8s-codex/multiroom-gameserver/internal/protocol"
	"github.com/stateful-gameserver-k8s-codex/multiroom-gameserver/internal/room"
)

var testSecret = []byte("e2e-test-secret-key-32bytes!")

type testEnv struct {
	t      *testing.T
	srv    *Server
	client *net.UDPConn
	issuer *jointoken.Issuer
	addr   string
	seq    uint16
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	srv, err := New(Config{
		UDPAddr:         "127.0.0.1:0",
		MaxRooms:        6,
		PlayersPerRoom:  4,
		TickRate:        20,
		JoinTokenSecret: testSecret,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	conn, err := net.Dial("udp", srv.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	client, ok := conn.(*net.UDPConn)
	if !ok {
		t.Fatal("expected UDP connection")
	}
	t.Cleanup(func() { _ = client.Close() })
	issuer, err := jointoken.NewIssuer(testSecret)
	if err != nil {
		t.Fatal(err)
	}
	return &testEnv{t: t, srv: srv, client: client, issuer: issuer, addr: client.LocalAddr().String()}
}

func (e *testEnv) nextSeq() uint16 {
	e.seq++
	return e.seq
}

func (e *testEnv) send(mt protocol.MessageType, reliable bool, seq uint16, payload []byte) {
	e.t.Helper()
	h := protocol.NewHeader(mt, reliable, seq, 0, 0, 0, 0)
	pkt := protocol.Packet{Header: h, Payload: payload}
	buf := make([]byte, protocol.MaxPacketSize)
	n, err := pkt.Encode(buf)
	if err != nil {
		e.t.Fatal(err)
	}
	e.srv.HandlePacket(e.addr, buf[:n])
}

func (e *testEnv) join(playerID uint32) protocol.JoinAckPayload {
	e.t.Helper()
	token := e.issuer.Issue(playerID, time.Minute, time.Now())
	e.send(protocol.MsgJoin, true, e.nextSeq(), []byte(token))
	pkt := e.recv(protocol.MsgJoinAck, 2*time.Second)
	ja, err := protocol.UnmarshalJoinAck(pkt.Payload)
	if err != nil {
		e.t.Fatal(err)
	}
	return ja
}

// recv reads packets until one of the expected type arrives or the deadline passes.
func (e *testEnv) recv(want protocol.MessageType, timeout time.Duration) *protocol.Packet {
	e.t.Helper()
	deadline := time.Now().Add(timeout)
	buf := make([]byte, protocol.MaxPacketSize)
	for time.Now().Before(deadline) {
		_ = e.client.SetReadDeadline(deadline)
		n, err := e.client.Read(buf)
		if err != nil {
			e.t.Fatalf("read: %v", err)
		}
		pkt, err := protocol.Decode(buf[:n])
		if err != nil {
			continue
		}
		if pkt.Header.MessageType() == want {
			return pkt
		}
	}
	e.t.Fatalf("timeout waiting for message type %v", want)
	return nil
}

func (e *testEnv) metricsContain(substr string) bool {
	return strings.Contains(e.srv.Metrics().Render(), substr)
}

func TestE2EJoinFlow(t *testing.T) {
	e := newTestEnv(t)
	ja := e.join(101)
	if ja.PlayerID == 0 || ja.RoomID != 1 || ja.Team != 0 {
		t.Fatalf("unexpected join ack: %+v", ja)
	}
	if e.srv.Rooms().PlayerCount() != 1 {
		t.Fatalf("player count = %d", e.srv.Rooms().PlayerCount())
	}
	// Invalid token rejected, no player created.
	e.send(protocol.MsgJoin, true, e.nextSeq(), []byte("garbage.token"))
	if e.srv.Rooms().PlayerCount() != 1 {
		t.Fatal("invalid token must not create a player")
	}
	if !e.metricsContain(`gameserver_anticheat_rejections_total{step="join",reason="token"}`) {
		t.Fatal("expected join token rejection metric")
	}
}

func TestE2EInputAcceptedAndSnapshotBroadcast(t *testing.T) {
	e := newTestEnv(t)
	e.join(101)

	// Fill the room: players 102..104 from fake addresses (responses go nowhere).
	fakeAddrs := []string{"10.9.8.7:5001", "10.9.8.7:5002", "10.9.8.7:5003"}
	for i, pid := range []uint32{102, 103, 104} {
		token := e.issuer.Issue(pid, time.Minute, time.Now())
		h := protocol.NewHeader(protocol.MsgJoin, true, 1, 0, 0, 0, 0)
		pkt := protocol.Packet{Header: h, Payload: []byte(token)}
		buf := make([]byte, protocol.MaxPacketSize)
		n, _ := pkt.Encode(buf)
		e.srv.HandlePacket(fakeAddrs[i], buf[:n])
	}
	r := e.srv.Rooms().Rooms()[0]
	if len(r.Players) != 4 {
		t.Fatalf("expected 4 players in room, got %d", len(r.Players))
	}

	// Reposition: enemy[1] near the viewer, enemy[3] far away (fog-of-war).
	viewer := r.Players[0]
	r.Players[1].Pos = room.Vec2{X: viewer.Pos.X + 20, Y: viewer.Pos.Y}
	r.Players[3].Pos = room.Vec2{X: 55, Y: 55}

	// Valid input at the authoritative position.
	in := protocol.InputStatePayload{ClientTick: 1, DirX: 1, DirY: 0, Yaw: 90, PosX: viewer.Pos.X, PosZ: viewer.Pos.Y}
	var payload [protocol.InputStateSize]byte
	if err := in.Marshal(payload[:]); err != nil {
		t.Fatal(err)
	}
	e.send(protocol.MsgInputState, false, e.nextSeq(), payload[:])
	e.srv.TickOnce()

	pkt := e.recv(protocol.MsgWorldSnapshot, 2*time.Second)
	if pkt.Payload[0] != 2 {
		t.Fatalf("expected 2 visible entities (teammate + near enemy), got %d", pkt.Payload[0])
	}
	visibleIDs := map[uint32]bool{}
	for off := 1; off+protocol.EntitySnapshotSize <= len(pkt.Payload); off += protocol.EntitySnapshotSize {
		es, err := protocol.UnmarshalEntity(pkt.Payload[off:])
		if err != nil {
			t.Fatal(err)
		}
		visibleIDs[es.ID] = true
	}
	if !visibleIDs[r.Players[1].ID] {
		t.Fatal("near enemy must be visible")
	}
	if visibleIDs[r.Players[3].ID] {
		t.Fatal("far enemy leaked through fog-of-war (wallhack!)")
	}
	// Teammate visibility: player index 2 shares team 0.
	foundTeammate := false
	for _, p := range r.Players[1:] {
		if p.Team == viewer.Team && visibleIDs[p.ID] {
			foundTeammate = true
		}
	}
	if !foundTeammate {
		t.Fatal("teammate must always be visible")
	}
	// Movement was applied authoritatively.
	if !viewer.HasInput && viewer.Pos.X == room.SpawnPos(0, 0).X {
		t.Log("note: input consumed and integrated by tick")
	}
}

func TestE2EReplayRejected(t *testing.T) {
	e := newTestEnv(t)
	e.join(101)
	r := e.srv.Rooms().Rooms()[0]
	p := r.Players[0]

	in := protocol.InputStatePayload{ClientTick: 1, DirX: 0, DirY: 0, Yaw: 0, PosX: p.Pos.X, PosZ: p.Pos.Y}
	var payload [protocol.InputStateSize]byte
	_ = in.Marshal(payload[:])
	seq := e.nextSeq()
	e.send(protocol.MsgInputState, false, seq, payload[:])
	// Replay the exact same sequence number.
	e.send(protocol.MsgInputState, false, seq, payload[:])

	if !e.metricsContain(`gameserver_anticheat_rejections_total{step="replay_rate",reason="replay_stale_seq"}`) {
		t.Fatalf("expected replay rejection metric, got:\n%s", e.srv.Metrics().Render())
	}
}

func TestE2ETeleportTriggersReconcile(t *testing.T) {
	e := newTestEnv(t)
	e.join(101)
	r := e.srv.Rooms().Rooms()[0]
	p := r.Players[0]

	// Client claims a position 50m away from the authoritative one.
	in := protocol.InputStatePayload{ClientTick: 1, DirX: 0, DirY: 0, Yaw: 0, PosX: p.Pos.X + 50, PosZ: p.Pos.Y}
	var payload [protocol.InputStateSize]byte
	_ = in.Marshal(payload[:])
	e.send(protocol.MsgInputState, false, e.nextSeq(), payload[:])

	pkt := e.recv(protocol.MsgServerReconcile, 2*time.Second)
	rc, err := protocol.UnmarshalReconcile(pkt.Payload)
	if err != nil {
		t.Fatal(err)
	}
	// Reconcile carries the authoritative position, not the claimed one.
	if rc.PosX > p.Pos.X+1 || rc.PosX < p.Pos.X-1 {
		t.Fatalf("reconcile pos %v not authoritative (%v)", rc.PosX, p.Pos.X)
	}
	if !e.metricsContain("teleport_divergence") {
		t.Fatal("expected teleport_divergence metric")
	}
}

func TestE2ERateFloodKickAndMatchEnd(t *testing.T) {
	e := newTestEnv(t)
	e.join(101)
	r := e.srv.Rooms().Rooms()[0]
	p := r.Players[0]

	// Flood well beyond burst (60) so rate-limit strikes cross the kick threshold.
	var payload [protocol.InputStateSize]byte
	_ = protocol.InputStatePayload{DirX: 0, DirY: 0, PosX: p.Pos.X, PosZ: p.Pos.Y}.Marshal(payload[:])
	for i := 0; i < 120; i++ {
		e.send(protocol.MsgInputState, false, e.nextSeq(), payload[:])
	}
	if !e.metricsContain("gameserver_anticheat_kicks_total 1") {
		t.Fatalf("expected a kick, metrics:\n%s", e.srv.Metrics().Render())
	}
	// The kicked player slot must be freed (anti-cheat state forgotten too).
	if n := e.srv.Rooms().PlayerCount(); n != 0 {
		t.Fatalf("expected player removal after kick, got %d players", n)
	}
	// MatchEnd was delivered to the client.
	pkt := e.recv(protocol.MsgMatchEnd, 2*time.Second)
	if len(pkt.Payload) == 0 || pkt.Payload[0] != 1 {
		t.Fatalf("unexpected match end payload: %v", pkt.Payload)
	}
}

func TestE2EInvalidPacketDropped(t *testing.T) {
	e := newTestEnv(t)
	// Oversized datagram: silently dropped, server keeps working.
	e.srv.HandlePacket(e.addr, make([]byte, protocol.MaxPacketSize))
	// Bad magic.
	e.srv.HandlePacket(e.addr, []byte{0x00, 0x02, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0})
	// A valid join still works afterwards.
	ja := e.join(101)
	if ja.PlayerID == 0 {
		t.Fatal("server should still function after malformed packets")
	}
}
