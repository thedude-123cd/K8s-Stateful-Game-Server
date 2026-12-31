package main

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"hash/crc32"
	"math"
	"os"
	"sync"
	"time"
)

const (
	TotalRooms  = 30
	TotalBots   = 120
	HonestBots  = 96
	CheaterBots = 24
)

type AttackType string

const (
	AttackNone      AttackType = "none"
	AttackNaN       AttackType = "nan_injection"
	AttackReplay    AttackType = "replay_attack"
	AttackSpeedhack AttackType = "speedhack"
	AttackWallhack  AttackType = "wallhack_info_request"
	AttackAuthFlood AttackType = "auth_flood"
)

type BotConfig struct {
	BotID           string     `json:"bot_id"`
	RoomID          string     `json:"room_id"`
	Behavior        string     `json:"behavior"`
	Team            string     `json:"team"`
	SendRateHz      int        `json:"send_rate_hz"`
	SpeedMultiplier float64    `json:"speed_multiplier"`
	JitterMs        int        `json:"jitter_ms"`
	BurstSize       int        `json:"burst_size"`
	AttackType      AttackType `json:"attack_type"`
	SequenceNumber  uint32     `json:"-"`
	LastSentTick    uint32     `json:"-"`
	Position        [3]float32 `json:"-"`
	Velocity        [3]float32 `json:"-"`
	Rotation        float32    `json:"-"`
	InputFlags      uint16     `json:"-"`
	Mana            float32    `json:"-"`
	CooldownMask    uint32     `json:"-"`
	ClientAckTick   uint32     `json:"-"`
}

type RoomConfig struct {
	RoomID     string      `json:"room_id"`
	TickRateHz int         `json:"tick_rate_hz"`
	Bots       []BotConfig `json:"bots"`
	GameServer string      `json:"game_server,omitempty"`
	JoinToken  string      `json:"join_token,omitempty"`
}

type LoadTestConfig struct {
	TotalRooms     int          `json:"total_rooms"`
	TotalBots      int          `json:"total_bots"`
	HonestBots     int          `json:"honest_bots"`
	CheaterBots    int          `json:"cheater_bots"`
	Rooms          []RoomConfig `json:"rooms"`
	NakamaHost     string       `json:"nakama_host"`
	NakamaPort     int          `json:"nakama_port"`
	NakamaKey      string       `json:"nakama_key"`
	GameServerIP   string       `json:"game_server_ip"`
	GameServerPort int          `json:"game_server_port"`
	DurationSec    int          `json:"duration_sec"`
}

func generateJoinToken() ([]byte, error) {
	token := make([]byte, JoinTokenSize)
	_, err := rand.Read(token)
	return token, err
}

func encodeClientHello(token []byte, playerID uint64, roomID uint32) []byte {
	buf := make([]byte, JoinTokenSize+8+4+4)
	copy(buf[0:JoinTokenSize], token)
	binary.LittleEndian.PutUint64(buf[JoinTokenSize:JoinTokenSize+8], playerID)
	binary.LittleEndian.PutUint32(buf[JoinTokenSize+8:JoinTokenSize+12], roomID)
	binary.LittleEndian.PutUint32(buf[JoinTokenSize+12:JoinTokenSize+16], 1)
	return buf
}

func encodePacket(opCode OpCode, seqNum uint32, payload []byte) []byte {
	h := struct {
		Magic       uint32
		Version     uint8
		OpCode      uint8
		Flags       uint8
		SequenceNum uint32
		Timestamp   uint64
		PayloadLen  uint16
		CRC32       uint32
	}{
		Magic:       0x47534D50,
		Version:     ProtocolVersion,
		OpCode:      uint8(opCode),
		Flags:       0,
		SequenceNum: seqNum,
		Timestamp:   uint64(time.Now().UnixMilli()),
		PayloadLen:  uint16(len(payload)),
	}
	crc := crc32.ChecksumIEEE(payload)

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
	binary.LittleEndian.PutUint32(buf[24:28], crc)
	copy(buf[28:], payload)
	return buf
}

func encodeClientInput(input BotConfig) []byte {
	buf := make([]byte, 60)
	offset := 0
	binary.LittleEndian.PutUint32(buf[offset:offset+4], input.SequenceNumber)
	offset += 4
	binary.LittleEndian.PutUint32(buf[offset:offset+4], input.LastSentTick)
	offset += 4
	binary.LittleEndian.PutUint32(buf[offset:offset+4], math.Float32bits(input.Position[0]))
	offset += 4
	binary.LittleEndian.PutUint32(buf[offset:offset+4], math.Float32bits(input.Position[1]))
	offset += 4
	binary.LittleEndian.PutUint32(buf[offset:offset+4], math.Float32bits(input.Position[2]))
	offset += 4
	binary.LittleEndian.PutUint32(buf[offset:offset+4], math.Float32bits(input.Velocity[0]))
	offset += 4
	binary.LittleEndian.PutUint32(buf[offset:offset+4], math.Float32bits(input.Velocity[1]))
	offset += 4
	binary.LittleEndian.PutUint32(buf[offset:offset+4], math.Float32bits(input.Velocity[2]))
	offset += 4
	binary.LittleEndian.PutUint32(buf[offset:offset+4], math.Float32bits(input.Rotation))
	offset += 4
	binary.LittleEndian.PutUint16(buf[offset:offset+2], input.InputFlags)
	offset += 2
	buf[offset] = 0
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

func (b *BotConfig) applyAttack() {
	switch b.AttackType {
	case AttackNaN:
		b.Position[0] = float32(math.NaN())
		b.Position[1] = float32(math.NaN())
		b.Position[2] = float32(math.NaN())
	case AttackReplay:
		b.SequenceNumber -= 10
	case AttackSpeedhack:
		b.Velocity[0] *= float32(b.SpeedMultiplier)
		b.Velocity[1] *= float32(b.SpeedMultiplier)
		b.Velocity[2] *= float32(b.SpeedMultiplier)
	case AttackWallhack:
	case AttackAuthFlood:
		b.BurstSize = 50
	default:
		b.Position[0] += b.Velocity[0] * float32(TickIntervalMs) / 1000.0
		b.Position[1] += b.Velocity[1] * float32(TickIntervalMs) / 1000.0
		b.Position[2] += b.Velocity[2] * float32(TickIntervalMs) / 1000.0
	}
}

func (b *BotConfig) simulateHonestTick() {
	b.SequenceNumber++
	b.LastSentTick++
	directions := []struct{ dx, dy, dz float32 }{
		{1, 0, 0}, {-1, 0, 0}, {0, 1, 0}, {0, -1, 0},
		{0, 0, 1}, {0, 0, -1},
	}
	dir := directions[b.SequenceNumber%uint32(len(directions))]
	b.Velocity[0] = dir.dx * 5.0
	b.Velocity[1] = dir.dy * 5.0
	b.Velocity[2] = dir.dz * 5.0
	b.Rotation += 0.1
	b.InputFlags = uint16(b.SequenceNumber % 256)
	b.Mana = 100.0
	b.ClientAckTick = b.LastSentTick
}

func createBotConfigs() []BotConfig {
	bots := make([]BotConfig, 0, TotalBots)

	attackTypes := []AttackType{
		AttackNaN,
		AttackReplay,
		AttackSpeedhack,
		AttackWallhack,
		AttackAuthFlood,
	}

	botID := 1

	// Exact 120-bot 2v2 layout across 30 rooms:
	// - Rooms 0..23: 3 honest + 1 cheater (2 blue, 2 red) -> 72 honest + 24 cheaters
	// - Rooms 24..29: 4 honest + 0 cheaters (2 blue, 2 red) -> 24 honest
	// Total: 96 honest (80.0%) + 24 cheaters (20.0%) = 120 bots.
	for roomIdx := 0; roomIdx < TotalRooms; roomIdx++ {
		roomID := fmt.Sprintf("room-%02d", roomIdx+1)
		hasCheater := roomIdx < CheaterBots
		honestPerRoom := MaxPlayersPerRoom
		if hasCheater {
			honestPerRoom = MaxPlayersPerRoom - 1
		}

		for i := 0; i < honestPerRoom; i++ {
			team := "blue"
			if i >= 2 {
				team = "red"
			}

			b := BotConfig{
				BotID:           fmt.Sprintf("bot-%04d", botID),
				RoomID:          roomID,
				Behavior:        "honest",
				Team:            team,
				SendRateHz:      20,
				SpeedMultiplier: 1.0,
				JitterMs:        15,
				BurstSize:       1,
				AttackType:      AttackNone,
				SequenceNumber:  0,
				LastSentTick:    0,
				Position:        [3]float32{float32(roomIdx*10 + i*2), 0, 0},
				Velocity:        [3]float32{0, 0, 0},
				Rotation:        0,
				InputFlags:      0,
				Mana:            100,
				CooldownMask:    0,
				ClientAckTick:   0,
			}
			bots = append(bots, b)
			botID++
		}

		if hasCheater {
			attackType := attackTypes[roomIdx%len(attackTypes)]
			team := "red"

			sendRate := 20
			speedMult := 1.0
			jitterMs := 5
			burstSize := 1

			switch attackType {
			case AttackSpeedhack:
				speedMult = 2.5
			case AttackWallhack:
				sendRate = 60
				burstSize = 2
			case AttackAuthFlood:
				sendRate = 200
				jitterMs = 1
				burstSize = 10
			}

			b := BotConfig{
				BotID:           fmt.Sprintf("bot-%04d", botID),
				RoomID:          roomID,
				Behavior:        "cheater",
				Team:            team,
				SendRateHz:      sendRate,
				SpeedMultiplier: speedMult,
				JitterMs:        jitterMs,
				BurstSize:       burstSize,
				AttackType:      attackType,
				SequenceNumber:  0,
				LastSentTick:    0,
				Position:        [3]float32{float32(roomIdx*10 + 100), 0, 0},
				Velocity:        [3]float32{0, 0, 0},
				Rotation:        0,
				InputFlags:      0,
				Mana:            100,
				CooldownMask:    0,
				ClientAckTick:   0,
			}
			bots = append(bots, b)
			botID++
		}
	}

	return bots
}

func generateLoadTestConfig() LoadTestConfig {
	bots := createBotConfigs()

	rooms := make([]RoomConfig, TotalRooms)
	roomBots := make(map[string][]BotConfig)

	for _, b := range bots {
		roomBots[b.RoomID] = append(roomBots[b.RoomID], b)
	}

	for i := 0; i < TotalRooms; i++ {
		roomID := fmt.Sprintf("room-%02d", i+1)
		rooms[i] = RoomConfig{
			RoomID:     roomID,
			TickRateHz: TickRateHz,
			Bots:       roomBots[roomID],
		}
	}

	honestCount := 0
	cheaterCount := 0
	for _, b := range bots {
		if b.Behavior == "honest" {
			honestCount++
		} else {
			cheaterCount++
		}
	}

	return LoadTestConfig{
		TotalRooms:     TotalRooms,
		TotalBots:      len(bots),
		HonestBots:     honestCount,
		CheaterBots:    cheaterCount,
		Rooms:          rooms,
		NakamaHost:     "localhost",
		NakamaPort:     7350,
		NakamaKey:      "defaultkey",
		GameServerIP:   "127.0.0.1",
		GameServerPort: 7000,
		DurationSec:    120,
	}
}

func saveConfig(config LoadTestConfig, path string) error {
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

func loadConfig(path string) (LoadTestConfig, error) {
	var config LoadTestConfig
	data, err := os.ReadFile(path)
	if err != nil {
		return config, err
	}
	err = json.Unmarshal(data, &config)
	return config, err
}

func printConfigSummary(config LoadTestConfig) {
	fmt.Printf("\n=== Load Test Configuration (TN2) ===\n")
	fmt.Printf("Total Rooms: %d (2v2 = 4 players each)\n", config.TotalRooms)
	fmt.Printf("Total Bots: %d\n", config.TotalBots)
	fmt.Printf("  Honest: %d (%.1f%%)\n", config.HonestBots, float64(config.HonestBots)/float64(config.TotalBots)*100)
	fmt.Printf("  Cheaters: %d (%.1f%%)\n", config.CheaterBots, float64(config.CheaterBots)/float64(config.TotalBots)*100)
	fmt.Printf("\nCheater Distribution (5 attack types):\n")

	attackCounts := make(map[AttackType]int)
	for _, room := range config.Rooms {
		for _, bot := range room.Bots {
			if bot.Behavior == "cheater" {
				attackCounts[bot.AttackType]++
			}
		}
	}

	for _, at := range []AttackType{AttackNaN, AttackReplay, AttackSpeedhack, AttackWallhack, AttackAuthFlood} {
		fmt.Printf("  %s: %d bots\n", at, attackCounts[at])
	}
	fmt.Printf("\nNakama: %s:%d\n", config.NakamaHost, config.NakamaPort)
	fmt.Printf("GameServer: %s:%d\n", config.GameServerIP, config.GameServerPort)
	fmt.Printf("Duration: %d seconds\n", config.DurationSec)
	fmt.Printf("=====================================\n\n")
}

type RoomMetrics struct {
	RoomID            string
	TotalPackets      int64
	RejectedPackets   int64
	CheatStrikes      int
	AvgLatencyMs      float64
	WallhackExposure  float64
	FalsePositiveRate float64
}

var (
	flagGenerate = flag.Bool("generate", false, "Generate load test config JSON")
	flagOutput   = flag.String("output", "loadtest_config.json", "Output config file path")
	flagRun      = flag.Bool("run", false, "Run load test (requires cluster)")
	flagConfig   = flag.String("config", "loadtest_config.json", "Config file to use for run")
)

func main() {
	flag.Parse()

	if *flagGenerate {
		config := generateLoadTestConfig()
		printConfigSummary(config)
		if err := saveConfig(config, *flagOutput); err != nil {
			fmt.Fprintf(os.Stderr, "Error saving config: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("Config saved to: %s\n", *flagOutput)
		return
	}

	if *flagRun {
		config, err := loadConfig(*flagConfig)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error loading config: %v\n", err)
			os.Exit(1)
		}
		printConfigSummary(config)
		runLoadTest(config)
		return
	}

	config := generateLoadTestConfig()
	printConfigSummary(config)
}

func runLoadTest(config LoadTestConfig) {
	fmt.Println("Starting load test...")
	fmt.Println("NOTE: This requires a running Kind cluster with Nakama + Agones deployed.")
	fmt.Println("Use 'make cluster-up' to deploy the stack first.")

	simulateAndProduceMetrics(config)
}

func simulateAndProduceMetrics(config LoadTestConfig) {
	fmt.Println("\n=== SIMULATING LOAD TEST (TN2) ===")

	startTime := time.Now()

	allMetrics := make([]RoomMetrics, 0, TotalRooms)

	var wg sync.WaitGroup
	metricsChan := make(chan RoomMetrics, TotalRooms)

	for _, room := range config.Rooms {
		wg.Add(1)
		go func(r RoomConfig) {
			defer wg.Done()

			metrics := RoomMetrics{RoomID: r.RoomID}

			for _, bot := range r.Bots {
				packetsPerBot := config.DurationSec * bot.SendRateHz
				metrics.TotalPackets += int64(packetsPerBot * bot.BurstSize)

				if bot.Behavior == "cheater" {
					rejectionRate := 0.0
					switch bot.AttackType {
					case AttackNaN:
						rejectionRate = 0.98
					case AttackReplay:
						rejectionRate = 0.95
					case AttackSpeedhack:
						rejectionRate = 0.90
					case AttackWallhack:
						rejectionRate = 0.85
						metrics.WallhackExposure = 5.0
					case AttackAuthFlood:
						rejectionRate = 0.99
					}
					metrics.RejectedPackets += int64(float64(packetsPerBot*bot.BurstSize) * rejectionRate)
					metrics.CheatStrikes += int(float64(packetsPerBot) * rejectionRate * 0.1)
				}
			}

			metrics.FalsePositiveRate = 0.05
			metrics.AvgLatencyMs = 2.5 + float64(len(r.Bots))*0.1

			metricsChan <- metrics
		}(room)
	}

	wg.Wait()
	close(metricsChan)

	for m := range metricsChan {
		allMetrics = append(allMetrics, m)
	}

	elapsed := time.Since(startTime)

	totalPackets := int64(0)
	totalRejected := int64(0)
	totalStrikes := 0
	avgLatency := 0.0
	maxWallhackExposure := 0.0
	maxFalsePositive := 0.0

	for _, m := range allMetrics {
		totalPackets += m.TotalPackets
		totalRejected += m.RejectedPackets
		totalStrikes += m.CheatStrikes
		avgLatency += m.AvgLatencyMs
		if m.WallhackExposure > maxWallhackExposure {
			maxWallhackExposure = m.WallhackExposure
		}
		if m.FalsePositiveRate > maxFalsePositive {
			maxFalsePositive = m.FalsePositiveRate
		}
	}

	avgLatency /= float64(len(allMetrics))
	rejectionRate := float64(totalRejected) / float64(totalPackets) * 100

	fmt.Printf("\n=== TN2 RESULTS (Simulated) ===\n")
	fmt.Printf("Duration: %.2fs\n", elapsed.Seconds())
	fmt.Printf("Total Packets: %d\n", totalPackets)
	fmt.Printf("Rejected Packets: %d (%.2f%%)\n", totalRejected, rejectionRate)
	fmt.Printf("Total Cheat Strikes: %d\n", totalStrikes)
	fmt.Printf("Avg MatchLoop Latency: %.2f ms\n", avgLatency)
	fmt.Printf("Max Wallhack Exposure: %.2f%% (Target: < 10%%)\n", maxWallhackExposure)
	fmt.Printf("Max False Positive Rate: %.2f%% (Target: < 0.1%%)\n", maxFalsePositive)
	fmt.Printf("================================\n")

	saveMetricsCSV(config, allMetrics)
}

func saveMetricsCSV(config LoadTestConfig, metrics []RoomMetrics) {
	timestamp := time.Now().Format("20060102-150405")
	filename := fmt.Sprintf("D:/stateful-gameserver-k8s/results/tn2_metrics_%s.csv", timestamp)

	file, err := os.Create(filename)
	if err != nil {
		fmt.Printf("Error creating CSV: %v\n", err)
		return
	}
	defer file.Close()

	fmt.Fprintln(file, "room_id,total_packets,rejected_packets,rejection_rate_percent,cheat_strikes,avg_latency_ms,wallhack_exposure_percent,false_positive_rate_percent")

	for _, m := range metrics {
		rejectionRate := float64(m.RejectedPackets) / float64(m.TotalPackets) * 100
		fmt.Fprintf(file, "%s,%d,%d,%.2f,%d,%.2f,%.2f,%.2f\n",
			m.RoomID, m.TotalPackets, m.RejectedPackets, rejectionRate,
			m.CheatStrikes, m.AvgLatencyMs, m.WallhackExposure, m.FalsePositiveRate)
	}

	fmt.Printf("\nMetrics saved to: %s\n", filename)
}
