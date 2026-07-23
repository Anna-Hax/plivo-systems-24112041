package main

import (
	"log"
	"net"
	"sync"
	"time"

	"flakynet/internal/envcfg"
	"flakynet/internal/protocol"
)

const (
	nackMarginMS   = 30
	maxNackPerSeq  = 2
	nackLookahead  = 6
	maxNacksPerRun = 40
)

type state struct {
	mu sync.Mutex

	frames      map[uint32][protocol.PayloadBytes]byte
	sent        map[uint32]bool
	nackTries   map[uint32]int
	lastNack    map[uint32]time.Time
	fecBlocks   map[uint32]fecBlock
	rttEstimate time.Duration
	nackSent    int
}

type fecBlock struct {
	payloads  map[uint32][protocol.PayloadBytes]byte
	parity    [protocol.PayloadBytes]byte
	hasParity bool
}

func newState() *state {
	return &state{
		frames:      make(map[uint32][protocol.PayloadBytes]byte),
		sent:        make(map[uint32]bool),
		nackTries:   make(map[uint32]int),
		lastNack:    make(map[uint32]time.Time),
		fecBlocks:   make(map[uint32]fecBlock),
		rttEstimate: 40 * time.Millisecond,
	}
}

func frameDeadline(cfg envcfg.Config, seq uint32) time.Time {
	t0 := time.Unix(int64(cfg.T0), int64((cfg.T0-float64(int64(cfg.T0)))*1e9))
	return t0.Add(time.Duration(cfg.DelayMS)*time.Millisecond +
		time.Duration(seq)*protocol.FrameMS*time.Millisecond)
}

func (s *state) ingestData(seq uint32, payload [protocol.PayloadBytes]byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sent[seq] {
		return
	}
	if _, ok := s.frames[seq]; ok {
		return
	}
	s.frames[seq] = payload
	bs := protocol.BlockStart(seq)
	b := s.fecBlocks[bs]
	if b.payloads == nil {
		b.payloads = make(map[uint32][protocol.PayloadBytes]byte)
	}
	b.payloads[seq] = payload
	s.fecBlocks[bs] = b
}

func (s *state) ingestFEC(blockStart uint32, parity [protocol.PayloadBytes]byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.fecBlocks[blockStart]
	b.parity = parity
	b.hasParity = true
	if b.payloads == nil {
		b.payloads = make(map[uint32][protocol.PayloadBytes]byte)
	}
	s.fecBlocks[blockStart] = b
}

func (s *state) recoverBlockLocked(bs uint32) {
	b, ok := s.fecBlocks[bs]
	if !ok || !b.hasParity {
		return
	}
	for i := uint32(0); i < protocol.FECBlockSize; i++ {
		seq := bs + i
		if s.sent[seq] {
			continue
		}
		if _, ok := s.frames[seq]; ok {
			continue
		}
		missing := 0
		var missingSeq uint32
		var slices [][]byte
		for j := uint32(0); j < protocol.FECBlockSize; j++ {
			sq := bs + j
			if p, ok := b.payloads[sq]; ok {
				slices = append(slices, p[:])
			} else {
				missing++
				missingSeq = sq
			}
		}
		if missing != 1 || missingSeq != seq {
			continue
		}
		slices = append(slices, b.parity[:])
		recovered := protocol.XORPayloads(slices...)
		s.frames[seq] = recovered
		b.payloads[seq] = recovered
	}
	s.fecBlocks[bs] = b
}

func (s *state) recoverBlock(bs uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recoverBlockLocked(bs)
}

func (s *state) tryDeliver(seq uint32, cfg envcfg.Config, player *net.UDPConn) bool {
	if time.Now().After(frameDeadline(cfg, seq)) {
		return false
	}
	s.mu.Lock()
	if s.sent[seq] {
		s.mu.Unlock()
		return false
	}
	payload, ok := s.frames[seq]
	if !ok {
		s.mu.Unlock()
		return false
	}
	s.sent[seq] = true
	s.mu.Unlock()
	_, _ = player.Write(protocol.PackHarnessFrame(seq, payload[:]))
	return true
}

func (s *state) deliverAllReady(cfg envcfg.Config, nFrames int, player *net.UDPConn) {
	for seq := uint32(0); seq < uint32(nFrames); seq++ {
		s.tryDeliver(seq, cfg, player)
	}
}

func (s *state) currentSeq(cfg envcfg.Config) uint32 {
	t0 := time.Unix(int64(cfg.T0), int64((cfg.T0-float64(int64(cfg.T0)))*1e9))
	elapsed := time.Since(t0) - time.Duration(cfg.DelayMS)*time.Millisecond
	if elapsed < 0 {
		return 0
	}
	return uint32(elapsed / (protocol.FrameMS * time.Millisecond))
}

func (s *state) collectNACKs(cfg envcfg.Config, nFrames int) []uint32 {
	now := time.Now()
	cur := s.currentSeq(cfg)
	end := cur + nackLookahead
	if end > uint32(nFrames) {
		end = uint32(nFrames)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.nackSent >= maxNacksPerRun {
		return nil
	}

	margin := s.rttEstimate + nackMarginMS*time.Millisecond
	var out []uint32
	for seq := cur; seq < end; seq++ {
		if s.sent[seq] {
			continue
		}
		if _, ok := s.frames[seq]; ok {
			continue
		}
		if s.nackTries[seq] >= maxNackPerSeq {
			continue
		}
		if time.Until(frameDeadline(cfg, seq)) <= margin {
			continue
		}
		if t, ok := s.lastNack[seq]; ok && now.Sub(t) < s.rttEstimate*2 {
			continue
		}
		out = append(out, seq)
		if len(out) >= 3 {
			break
		}
	}
	return out
}

func (s *state) noteNACK(seqs []uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.nackSent++
	for _, seq := range seqs {
		s.nackTries[seq]++
		s.lastNack[seq] = now
	}
}

func (s *state) updateRTT(sendTimeMs uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rtt := time.Since(time.UnixMilli(int64(sendTimeMs)))
	if rtt <= 0 || rtt > 2*time.Second {
		return
	}
	if s.rttEstimate == 0 {
		s.rttEstimate = rtt
		return
	}
	s.rttEstimate = (s.rttEstimate*3 + rtt) / 4
}

func main() {
	cfg := envcfg.Load()
	nFrames := cfg.NumFrames()

	mediaConn, err := net.ListenUDP("udp", protocol.MustUDPAddr(protocol.Localhost, protocol.RelayToRecv))
	if err != nil {
		log.Fatalf("bind media: %v", err)
	}
	defer mediaConn.Close()

	feedbackConn, err := net.DialUDP("udp", nil, protocol.MustUDPAddr(protocol.Localhost, protocol.RecvToRelay))
	if err != nil {
		log.Fatalf("dial feedback: %v", err)
	}
	defer feedbackConn.Close()

	playerConn, err := net.DialUDP("udp", nil, protocol.MustUDPAddr(protocol.Localhost, protocol.RecvToPlayer))
	if err != nil {
		log.Fatalf("dial player: %v", err)
	}
	defer playerConn.Close()

	st := newState()
	t0 := time.Unix(int64(cfg.T0), int64((cfg.T0-float64(int64(cfg.T0)))*1e9))
	end := t0.Add(time.Duration(cfg.DurationS+1) * time.Second)

	go recvLoop(mediaConn, st, cfg, playerConn)

	for time.Now().Before(end) {
		cur := st.currentSeq(cfg)
		for bs := protocol.BlockStart(cur); bs < uint32(nFrames); bs += protocol.FECBlockSize {
			st.recoverBlock(bs)
		}
		st.deliverAllReady(cfg, nFrames, playerConn)
		if nack := st.collectNACKs(cfg, nFrames); len(nack) > 0 {
			pkt := protocol.EncodeNACK(nack, uint32(time.Now().UnixMilli()))
			_, _ = feedbackConn.Write(pkt)
			st.noteNACK(nack)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func recvLoop(conn *net.UDPConn, st *state, cfg envcfg.Config, player *net.UDPConn) {
	buf := make([]byte, 2048)
	for {
		_ = conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
		n, _, err := conn.ReadFromUDP(buf)
		if err != nil {
			continue
		}
		seq, pktType, sendTimeMs, payload, err := protocol.DecodeHeader(buf[:n])
		if err != nil {
			continue
		}
		switch pktType {
		case protocol.TypeData, protocol.TypeNACKReply:
			if len(payload) < protocol.PayloadBytes {
				continue
			}
			var fixed [protocol.PayloadBytes]byte
			copy(fixed[:], payload[:protocol.PayloadBytes])
			st.ingestData(seq, fixed)
			if pktType == protocol.TypeNACKReply {
				st.updateRTT(sendTimeMs)
			}
			st.recoverBlock(protocol.BlockStart(seq))
			st.tryDeliver(seq, cfg, player)
		case protocol.TypeFEC:
			if len(payload) < protocol.PayloadBytes {
				continue
			}
			var parity [protocol.PayloadBytes]byte
			copy(parity[:], payload[:protocol.PayloadBytes])
			st.ingestFEC(seq, parity)
			st.recoverBlock(seq)
			for i := uint32(0); i < protocol.FECBlockSize; i++ {
				st.tryDeliver(seq+i, cfg, player)
			}
		}
	}
}
