// Package server wires the multi-room authoritative simulation, the 5-step
// anti-cheat pipeline, the AoI selective broadcast and the Agones lifecycle
// into a single 20 Hz UDP game server process (one Pod = up to 6 rooms x 2v2).
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/stateful-gameserver-k8s-codex/multiroom-gameserver/internal/anticheat"
	"github.com/stateful-gameserver-k8s-codex/multiroom-gameserver/internal/aoi"
	"github.com/stateful-gameserver-k8s-codex/multiroom-gameserver/internal/jointoken"
	"github.com/stateful-gameserver-k8s-codex/multiroom-gameserver/internal/metrics"
	"github.com/stateful-gameserver-k8s-codex/multiroom-gameserver/internal/protocol"
	"github.com/stateful-gameserver-k8s-codex/multiroom-gameserver/internal/room"
	"github.com/stateful-gameserver-k8s-codex/multiroom-gameserver/internal/sdkadapter"
)

// Default tuning constants.
const (
	defaultAoiRadius       float32 = 35
	defaultRTO                     = 150 * time.Millisecond
	maxReliableAttempts            = 10
	maxRecvReliableTracked         = 64
)

// Config configures the game server instance.
type Config struct {
	UDPAddr         string
	MetricsAddr     string
	MaxRooms        int
	PlayersPerRoom  int
	TickRate        int
	JoinTokenSecret []byte
	AntiCheat       anticheat.PipelineConfig
	AOIRadius       float32
	Now             func() time.Time
	Logger          *slog.Logger
	Lifecycle       sdkadapter.Lifecycle
	OnAllocated     func()
}

func (c *Config) applyDefaults() {
	if c.UDPAddr == "" {
		c.UDPAddr = ":7000"
	}
	if c.MetricsAddr == "" {
		c.MetricsAddr = ":9100"
	}
	if c.MaxRooms <= 0 {
		c.MaxRooms = 6
	}
	if c.PlayersPerRoom <= 0 {
		c.PlayersPerRoom = 4
	}
	if c.TickRate <= 0 {
		c.TickRate = 20
	}
	if c.AOIRadius <= 0 {
		c.AOIRadius = defaultAoiRadius
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Logger == nil {
		c.Logger = slog.Default()
	}
	if c.AntiCheat.RatePerSecond == 0 {
		c.AntiCheat = anticheat.DefaultPipelineConfig()
	}
	// Arena constants are owned by the room simulation; keep them in sync.
	c.AntiCheat.ArenaMin = room.ArenaMin
	c.AntiCheat.ArenaMax = room.ArenaMax
	c.AntiCheat.MaxSpeed = room.MaxSpeed
	c.AntiCheat.TicksPerSecond = float64(c.TickRate)
}

// Metric descriptors (names follow the research spec for Grafana panels).
var (
	descPackets = metrics.Desc{Name: "gameserver_udp_packets_total", Help: "UDP packets by direction and channel", LabelKeys: []string{"direction", "channel"}}
	descBytes   = metrics.Desc{Name: "gameserver_udp_bytes_total", Help: "UDP bytes by direction", LabelKeys: []string{"direction"}}
	descRejects = metrics.Desc{Name: "gameserver_anticheat_rejections_total", Help: "Anti-cheat rejections by step and reason", LabelKeys: []string{"step", "reason"}}
	descKicks   = metrics.Desc{Name: "gameserver_anticheat_kicks_total", Help: "Players kicked by the weighted strike system"}
	descStrikes = metrics.Desc{Name: "gameserver_anticheat_strikes_total", Help: "Weighted strikes recorded", LabelKeys: []string{"reason"}}
	descTickDur = metrics.Desc{Name: "gameserver_tick_duration_seconds", Help: "MatchLoop tick duration", LabelKeys: nil}
	descRooms   = metrics.Desc{Name: "gameserver_rooms", Help: "Active rooms in this Pod", LabelKeys: nil}
	descPlayers = metrics.Desc{Name: "gameserver_players", Help: "Joined players in this Pod", LabelKeys: nil}
)

var tickBuckets = []float64{0.0001, 0.00025, 0.0005, 0.001, 0.0025, 0.005, 0.01, 0.025, 0.05}

// Server is one multi-room GameServer instance.
type Server struct {
	cfg      Config
	rooms    *room.Server
	pipe     *anticheat.Pipeline
	tokens   *jointoken.Issuer
	m        *metrics.Registry
	grid     *aoi.Grid
	conn     net.PacketConn
	httpSrv  *http.Server
	logger   *slog.Logger
	now      func() time.Time
	dt       float32
	tickRate int

	mu               sync.Mutex
	sessions         map[string]*Session
	sessionsByPlayer map[uint32]*Session
	started          bool
}

// Session tracks per-connection protocol state.
type Session struct {
	mu           sync.Mutex
	addr         string
	room         *room.Room
	player       *room.Player
	joined       bool
	closed       bool
	inLastSeq    uint16 // latest client packet sequence received
	inSeqValid   bool
	clientAck    uint16 // latest server sequence the client acknowledged
	outSeq       uint16 // server sequence counter for outbound packets
	recvReliable map[uint16]bool
	reliable     []*reliableMsg
}

type reliableMsg struct {
	seq      uint16
	data     []byte
	nextSend time.Time
	attempts int
}

// New creates a server bound to the configured UDP address.
func New(cfg Config) (*Server, error) {
	cfg.applyDefaults()
	tokens, err := jointoken.NewIssuer(cfg.JoinTokenSecret)
	if err != nil {
		return nil, fmt.Errorf("server: join token issuer: %w", err)
	}
	conn, err := net.ListenPacket("udp", cfg.UDPAddr)
	if err != nil {
		return nil, fmt.Errorf("server: listen udp: %w", err)
	}
	return &Server{
		cfg:              cfg,
		rooms:            room.NewServer(cfg.MaxRooms, cfg.PlayersPerRoom),
		pipe:             anticheat.NewPipeline(cfg.AntiCheat),
		tokens:           tokens,
		m:                metrics.NewRegistry(),
		grid:             aoi.NewGrid(cfg.AOIRadius),
		conn:             conn,
		logger:           cfg.Logger,
		now:              cfg.Now,
		dt:               1 / float32(cfg.TickRate),
		tickRate:         cfg.TickRate,
		sessions:         make(map[string]*Session),
		sessionsByPlayer: make(map[uint32]*Session),
	}, nil
}

// Metrics exposes the Prometheus registry.
func (s *Server) Metrics() *metrics.Registry { return s.m }

// LocalAddr returns the bound UDP address (useful with ":0" in tests).
func (s *Server) LocalAddr() net.Addr { return s.conn.LocalAddr() }

// Rooms exposes the room simulation server.
func (s *Server) Rooms() *room.Server { return s.rooms }

// Pipeline exposes the anti-cheat pipeline.
func (s *Server) Pipeline() *anticheat.Pipeline { return s.pipe }

// Close releases the UDP socket (tests and graceful shutdown).
func (s *Server) Close() error { return s.conn.Close() }

// counter helpers -----------------------------------------------------------

func (s *Server) countPacket(direction string, reliable bool, size int) {
	ch := "unreliable"
	if reliable {
		ch = "reliable"
	}
	if c, err := s.m.Counter(descPackets, metrics.Labels{direction, ch}); err == nil {
		c.Inc(1)
	}
	s.countBytes(direction, size)
}

func (s *Server) countBytes(direction string, n int) {
	if c, err := s.m.Counter(descBytes, metrics.Labels{direction}); err == nil {
		c.Inc(float64(n))
	}
}

func (s *Server) countRejection(step anticheat.Step, reason string) {
	if c, err := s.m.Counter(descRejects, metrics.Labels{step.String(), reason}); err == nil {
		c.Inc(1)
	}
}

// Run starts the read loop, the tick loop and the metrics HTTP server.
// It blocks until ctx is cancelled, then shuts down gracefully.
func (s *Server) Run(ctx context.Context) error {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return errors.New("server: already running")
	}
	s.started = true
	s.mu.Unlock()

	if s.cfg.Lifecycle != nil {
		if err := s.cfg.Lifecycle.Reserve(ctx); err != nil {
			return fmt.Errorf("server: agones reserve: %w", err)
		}
	}

	mux := http.NewServeMux()
	mux.Handle("/metrics", s.m.Handler())
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	s.httpSrv = &http.Server{Addr: s.cfg.MetricsAddr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	metricsErr := make(chan error, 1)
	go func() {
		if err := s.httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			metricsErr <- err
		}
	}()

	go s.readLoop(ctx)

	ticker := time.NewTicker(time.Duration(float64(time.Second) / float64(s.tickRate)))
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			_ = s.httpSrv.Shutdown(context.WithoutCancel(ctx))
			_ = s.conn.Close()
			if s.cfg.Lifecycle != nil {
				_ = s.cfg.Lifecycle.Shutdown(ctx)
			}
			return nil
		case err := <-metricsErr:
			return err
		case <-ticker.C:
			s.TickOnce()
		}
	}
}

// readLoop reads datagrams until the connection closes or ctx is cancelled.
func (s *Server) readLoop(ctx context.Context) {
	buf := make([]byte, protocol.MaxPacketSize)
	for ctx.Err() == nil {
		_ = s.conn.SetReadDeadline(s.now().Add(250 * time.Millisecond))
		n, addr, err := s.conn.ReadFrom(buf)
		if err != nil {
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				continue
			}
			continue
		}
		s.HandlePacket(addr.String(), buf[:n])
	}
}

// HandlePacket decodes and dispatches one inbound datagram. Exported for tests.
func (s *Server) HandlePacket(addr string, raw []byte) {
	pkt, err := protocol.Decode(raw)
	if err != nil {
		s.countPacket("rx", false, len(raw))
		s.logger.Debug("dropping malformed packet", "addr", addr, "err", err)
		return
	}
	sess := s.sessionFor(addr)

	sess.mu.Lock()
	s.countPacket("rx", pkt.Header.Reliable(), 0)
	// Track inbound sequence for replay detection and piggybacked ACKs.
	if !sess.inSeqValid || protocol.SeqAfter(pkt.Header.Sequence, sess.inLastSeq) {
		sess.inLastSeq = pkt.Header.Sequence
		sess.inSeqValid = true
	}
	// Client-side ACK of server sequences (header.Ack + ack bitfield).
	if protocol.SeqAfter(pkt.Header.Ack, sess.clientAck) {
		sess.clientAck = pkt.Header.Ack
	}
	for k := uint16(0); k < 32; k++ {
		if pkt.Header.AckBitfield&(1<<k) != 0 {
			seq := pkt.Header.Ack - 1 - k
			if protocol.SeqAfter(seq, sess.clientAck) {
				sess.clientAck = seq
			}
		}
	}
	if pkt.Header.Reliable() {
		sess.recvReliable[pkt.Header.Sequence] = true
		if len(sess.recvReliable) > maxRecvReliableTracked {
			for seq := range sess.recvReliable {
				if int16(sess.inLastSeq-seq) > maxRecvReliableTracked {
					delete(sess.recvReliable, seq)
				}
			}
		}
	}
	sess.mu.Unlock()
	s.countBytes("rx", len(raw)-protocol.HeaderSize)

	switch pkt.Header.MessageType() {
	case protocol.MsgJoin:
		s.handleJoin(sess, pkt)
	case protocol.MsgInputState:
		s.handleInput(sess, pkt)
	case protocol.MsgImportantAction:
		s.handleAction(sess, pkt)
	case protocol.MsgPing:
		s.sendUnreliable(sess, protocol.MsgPong, nil)
	}
}

func (s *Server) sessionFor(addr string) *Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[addr]
	if !ok {
		sess = &Session{
			addr:         addr,
			recvReliable: make(map[uint16]bool),
		}
		s.sessions[addr] = sess
	}
	return sess
}

// handleJoin validates the Nakama-issued HMAC token and assigns a room slot.
func (s *Server) handleJoin(sess *Session, pkt *protocol.Packet) {
	token := string(pkt.Payload)
	playerID, err := s.tokens.Verify(token, s.now())
	if err != nil {
		s.logger.Warn("join rejected", "addr", sess.addr, "err", err)
		if c, mErr := s.m.Counter(descRejects, metrics.Labels{"join", "token"}); mErr == nil {
			c.Inc(1)
		}
		return
	}
	sess.mu.Lock()
	alreadyJoined := sess.joined
	sess.mu.Unlock()
	if alreadyJoined {
		s.sendJoinAck(sess) // duplicate join: re-send confirmation
		return
	}

	r, p, err := s.rooms.Join(jointoken.FormatPlayerName(playerID))
	if err != nil {
		s.logger.Error("join failed: room full", "err", err)
		return
	}
	sess.mu.Lock()
	sess.room = r
	sess.player = p
	sess.joined = true
	sess.mu.Unlock()

	s.mu.Lock()
	s.sessionsByPlayer[p.ID] = sess
	s.mu.Unlock()

	s.sendJoinAck(sess)
	s.updateGauges()

	// First player activity allocates the Agones GameServer (Ready -> Allocated).
	if s.cfg.Lifecycle != nil {
		if aErr := s.cfg.Lifecycle.Allocate(context.Background()); aErr != nil {
			s.logger.Error("agones allocate failed", "err", aErr)
		}
	}
	if s.cfg.OnAllocated != nil {
		s.cfg.OnAllocated()
	}
	s.logger.Info("player joined", "player", p.ID, "room", r.ID, "team", p.Team)
}

func (s *Server) sendJoinAck(sess *Session) {
	sess.mu.Lock()
	p := sess.player
	sess.mu.Unlock()
	if p == nil {
		return
	}
	var payload [protocol.JoinAckSize]byte
	_ = protocol.JoinAckPayload{
		PlayerID:   p.ID,
		RoomID:     sess.roomID(),
		Team:       p.Team,
		ServerTick: sess.roomTick(),
	}.Marshal(payload[:])
	s.sendReliable(sess, protocol.MsgJoinAck, payload[:])
}

func (sess *Session) roomID() uint16 {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if sess.room == nil {
		return 0
	}
	return sess.room.ID
}

func (sess *Session) roomTick() uint32 {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if sess.room == nil {
		return 0
	}
	return sess.room.Tick
}

// handleInput runs the anti-cheat pipeline over a movement input packet.
func (s *Server) handleInput(sess *Session, pkt *protocol.Packet) {
	sess.mu.Lock()
	joined, p := sess.joined, sess.player
	sess.mu.Unlock()
	if !joined || p == nil {
		return
	}
	in, err := protocol.UnmarshalInputState(pkt.Payload)
	if err != nil {
		s.countRejection(anticheat.StepSchema, anticheat.ReasonPayloadSchema)
		return
	}
	kctx := s.kinematicContext(p)
	decision := s.pipe.ProcessInput(p.ID, pkt, in, kctx, s.now())
	s.applyDecision(sess, decision)
	if decision.Accept {
		sess.mu.Lock()
		if sess.room != nil {
			sess.room.ApplyInput(p, in)
		}
		sess.mu.Unlock()
	}
}

// handleAction runs schema + authoritative cooldown/mana gating for abilities.
func (s *Server) handleAction(sess *Session, pkt *protocol.Packet) {
	sess.mu.Lock()
	joined, p := sess.joined, sess.player
	sess.mu.Unlock()
	if !joined || p == nil {
		return
	}
	action, err := protocol.UnmarshalImportantAction(pkt.Payload)
	if err != nil {
		s.countRejection(anticheat.StepSchema, anticheat.ReasonPayloadSchema)
		return
	}
	kctx := s.kinematicContext(p)
	decision := s.pipe.ValidateAction(p.ID, action, kctx, s.now())
	s.applyDecision(sess, decision)
	if decision.Accept {
		sess.mu.Lock()
		if sess.room != nil {
			sess.room.ApplyAction(p, action)
		}
		sess.mu.Unlock()
	}
}

// applyDecision records metrics and enqueues reconcile/kick reactions.
func (s *Server) applyDecision(sess *Session, d anticheat.Decision) {
	if d.Accept {
		return
	}
	s.countRejection(d.Step, d.Reason)
	if c, err := s.m.Counter(descStrikes, metrics.Labels{d.Reason}); err == nil {
		c.Inc(1)
	}
	if d.Reconcile {
		s.sendReconcile(sess)
	}
	if d.Kick {
		if c, err := s.m.Counter(descKicks, metrics.Labels{}); err == nil {
			c.Inc(1)
		}
		s.logger.Warn("kicking player (strike threshold)", "addr", sess.addr)
		s.sendMatchEnd(sess)
		s.removeSession(sess.addr)
	}
}

func (s *Server) sendReconcile(sess *Session) {
	sess.mu.Lock()
	p := sess.player
	sess.mu.Unlock()
	if p == nil {
		return
	}
	var payload [protocol.ReconcileSize]byte
	_ = protocol.ReconcilePayload{
		ServerTick:   sess.roomTick(),
		ProcessedSeq: sess.inSeq(),
		PosX:         p.Pos.X,
		PosZ:         p.Pos.Y,
		Yaw:          p.Yaw,
	}.Marshal(payload[:])
	s.sendReliable(sess, protocol.MsgServerReconcile, payload[:])
}

func (sess *Session) inSeq() uint16 {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	return sess.inLastSeq
}

func (s *Server) sendMatchEnd(sess *Session) {
	var payload [1]byte
	payload[0] = 1 // code: strike threshold
	s.sendReliable(sess, protocol.MsgMatchEnd, payload[:])
}

// kinematicContext builds the authoritative step-3 context for a player.
func (s *Server) kinematicContext(p *room.Player) anticheat.KinematicContext {
	return anticheat.KinematicContext{
		ServerPosX: p.Pos.X,
		ServerPosZ: p.Pos.Y,
		DT:         s.dt,
		CanDash:    p.CanDash(),
		CanFire:    p.CanFire(),
	}
}

// sendReliable queues a reliable message and attempts immediate delivery.
func (s *Server) sendReliable(sess *Session, mt protocol.MessageType, payload []byte) {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if sess.closed {
		return
	}
	sess.outSeq++
	data, err := s.encodePacketLocked(sess, mt, true, payload)
	if err != nil {
		return
	}
	msg := &reliableMsg{seq: sess.outSeq, data: data, nextSend: s.now(), attempts: 1}
	sess.reliable = append(sess.reliable, msg)
	s.writeFrameLocked(data, sess)
}

// sendUnreliable sends a fire-and-forget packet (snapshots, pongs).
func (s *Server) sendUnreliable(sess *Session, mt protocol.MessageType, payload []byte) {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if sess.closed {
		return
	}
	sess.outSeq++
	data, err := s.encodePacketLocked(sess, mt, false, payload)
	if err != nil {
		return
	}
	s.writeFrameLocked(data, sess)
}

// encodePacketLocked serializes an outbound packet. Caller must hold sess.mu.
func (s *Server) encodePacketLocked(sess *Session, mt protocol.MessageType, reliable bool, payload []byte) ([]byte, error) {
	bf := uint32(0)
	for seq := range sess.recvReliable {
		bf = protocol.SetAckBit(bf, sess.inLastSeq, seq)
	}
	h := protocol.NewHeader(mt, reliable, sess.outSeq, sess.inLastSeq, bf, sess.roomTickLocked(), 0)
	pkt := protocol.Packet{Header: h, Payload: payload}
	buf := make([]byte, protocol.MaxPacketSize)
	n, err := pkt.Encode(buf)
	if err != nil {
		return nil, err
	}
	out := make([]byte, n)
	copy(out, buf[:n])
	return out, nil
}

func (sess *Session) roomTickLocked() uint32 {
	if sess.room == nil {
		return 0
	}
	return sess.room.Tick
}

// writeFrameLocked writes a frame to the session address. Caller holds sess.mu.
func (s *Server) writeFrameLocked(data []byte, sess *Session) {
	ua, err := net.ResolveUDPAddr("udp", sess.addr)
	if err != nil {
		s.logger.Error("resolve addr", "addr", sess.addr, "err", err)
		return
	}
	if _, err := s.conn.WriteTo(data, ua); err != nil {
		s.logger.Debug("write failed", "addr", sess.addr, "err", err)
		return
	}
	s.countPacket("tx", false, len(data))
}

// TickOnce advances the simulation by one tick, broadcasts AoI-filtered
// snapshots and flushes reliable retransmissions. Exported for tests.
func (s *Server) TickOnce() {
	start := s.now()
	rooms := s.rooms.Rooms()
	for _, r := range rooms {
		r.Step(s.dt)
	}
	for _, r := range rooms {
		s.broadcastRoom(r)
	}
	s.flushReliable()
	s.updateGauges()

	if s.cfg.Lifecycle != nil {
		s.cfg.Lifecycle.Health()
	}
	if h, err := s.m.Histogram(descTickDur, metrics.Labels{}, tickBuckets); err == nil {
		h.Observe(s.now().Sub(start).Seconds())
	}
}

// broadcastRoom builds one AoI/Fog-of-War filtered snapshot per player (step 4).
func (s *Server) broadcastRoom(r *room.Room) {
	entities := make([]aoi.Entity, 0, len(r.Players))
	byID := make(map[uint32]*room.Player, len(r.Players))
	for _, p := range r.Players {
		byID[p.ID] = p
		entities = append(entities, aoi.Entity{ID: p.ID, Team: p.Team, X: p.Pos.X, Z: p.Pos.Y})
	}
	s.grid.Rebuild(entities)

	for _, p := range r.Players {
		s.mu.Lock()
		sess, ok := s.sessionsByPlayer[p.ID]
		s.mu.Unlock()
		if !ok {
			continue
		}
		visible := s.grid.VisibleTo(aoi.Entity{ID: p.ID, Team: p.Team, X: p.Pos.X, Z: p.Pos.Y}, s.cfg.AOIRadius)
		payload := make([]byte, 1+len(visible)*protocol.EntitySnapshotSize)
		payload[0] = byte(len(visible))
		offset := 1
		for _, e := range visible {
			q := byID[e.ID]
			if q == nil {
				continue
			}
			var flags uint8
			if q.Alive {
				flags |= protocol.EntityFlagAlive
			}
			if q.Dashing {
				flags |= protocol.EntityFlagDashing
			}
			if q.Firing {
				flags |= protocol.EntityFlagFiring
			}
			_ = protocol.EntitySnapshot{
				ID:     q.ID,
				Team:   q.Team,
				Flags:  flags,
				Health: uint8(math.Round(float64(q.Health))),
				PosX:   protocol.Quantize(q.Pos.X, room.ArenaMin, room.ArenaMax),
				PosZ:   protocol.Quantize(q.Pos.Y, room.ArenaMin, room.ArenaMax),
				VelX:   int16(math.Round(float64(q.Vel.X) * 100)),
				Yaw:    uint16(math.Mod(float64(q.Yaw)*100, 65536)),
			}.Marshal(payload[offset:])
			offset += protocol.EntitySnapshotSize
		}
		s.sendSnapshot(sess, payload)
	}
}

func (s *Server) sendSnapshot(sess *Session, payload []byte) {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if sess.closed {
		return
	}
	sess.outSeq++
	bf := uint32(0)
	for seq := range sess.recvReliable {
		bf = protocol.SetAckBit(bf, sess.inLastSeq, seq)
	}
	changeMask := uint8(0)
	if len(payload) > 1 {
		changeMask = 0x01
	}
	h := protocol.NewHeader(protocol.MsgWorldSnapshot, false, sess.outSeq, sess.inLastSeq, bf, sess.roomTickLocked(), changeMask)
	pkt := protocol.Packet{Header: h, Payload: payload}
	buf := make([]byte, protocol.MaxPacketSize)
	n, err := pkt.Encode(buf)
	if err != nil {
		return
	}
	data := make([]byte, n)
	copy(data, buf[:n])
	s.writeFrameLocked(data, sess)
}

// flushReliable retransmits unacknowledged reliable messages after the RTO
// and drops messages that exceeded the attempt budget.
func (s *Server) flushReliable() {
	s.mu.Lock()
	sessions := make([]*Session, 0, len(s.sessions))
	for _, sess := range s.sessions {
		sessions = append(sessions, sess)
	}
	s.mu.Unlock()

	now := s.now()
	for _, sess := range sessions {
		sess.mu.Lock()
		remaining := sess.reliable[:0]
		for _, msg := range sess.reliable {
			if protocol.SeqAfter(sess.clientAck, msg.seq) {
				continue // acknowledged by client header.Ack
			}
			if now.Before(msg.nextSend) {
				remaining = append(remaining, msg)
				continue
			}
			if msg.attempts >= maxReliableAttempts {
				s.logger.Warn("dropping reliable message after max attempts", "addr", sess.addr, "seq", msg.seq)
				continue
			}
			msg.attempts++
			msg.nextSend = now.Add(defaultRTO)
			remaining = append(remaining, msg)
			s.writeFrameLocked(msg.data, sess)
		}
		sess.reliable = remaining
		sess.mu.Unlock()
	}
}

// removeSession detaches a session and frees its player slot.
func (s *Server) removeSession(addr string) {
	s.mu.Lock()
	sess, ok := s.sessions[addr]
	if ok {
		delete(s.sessions, addr)
	}
	s.mu.Unlock()
	if !ok {
		return
	}

	sess.mu.Lock()
	sess.closed = true
	p, r := sess.player, sess.room
	sess.mu.Unlock()

	if p != nil {
		s.pipe.ForgetPlayer(p.ID)
		s.mu.Lock()
		delete(s.sessionsByPlayer, p.ID)
		s.mu.Unlock()
		if r != nil {
			r.RemovePlayer(p)
		}
	}
	s.updateGauges()
}

func (s *Server) updateGauges() {
	if g, err := s.m.Gauge(descRooms, metrics.Labels{}); err == nil {
		g.Set(float64(s.rooms.RoomCount()))
	}
	if g, err := s.m.Gauge(descPlayers, metrics.Labels{}); err == nil {
		g.Set(float64(s.rooms.PlayerCount()))
	}
}
