package main

import (
	"log"
	"net"
	"sync"
	"time"

	"flakynet/internal/envcfg"
	"flakynet/internal/protocol"
)

const playoutLeadMS = 5

type fecBlock struct {
	payloads  map[uint32][protocol.PayloadBytes]byte
	parity    [protocol.PayloadBytes]byte
	hasParity bool
}

type JitterBuffer struct {
	mu        sync.Mutex
	frames    map[uint32][protocol.PayloadBytes]byte
	played    map[uint32]bool
	fecBlocks map[uint32]fecBlock
}

func newJitterBuffer() *JitterBuffer {
	return &JitterBuffer{
		frames:    make(map[uint32][protocol.PayloadBytes]byte),
		played:    make(map[uint32]bool),
		fecBlocks: make(map[uint32]fecBlock),
	}
}

func (jb *JitterBuffer) insert(seq uint32, payload [protocol.PayloadBytes]byte) {
	jb.mu.Lock()
	defer jb.mu.Unlock()
	if jb.played[seq] {
		return
	}
	if _, ok := jb.frames[seq]; ok {
		return
	}
	jb.frames[seq] = payload

	bs := protocol.BlockStart(seq)
	b := jb.fecBlocks[bs]
	if b.payloads == nil {
		b.payloads = make(map[uint32][protocol.PayloadBytes]byte)
	}
	b.payloads[seq] = payload
	jb.fecBlocks[bs] = b
}

func (jb *JitterBuffer) ingestFEC(blockStart uint32, parity [protocol.PayloadBytes]byte) {
	jb.mu.Lock()
	defer jb.mu.Unlock()
	b := jb.fecBlocks[blockStart]
	b.parity = parity
	b.hasParity = true
	if b.payloads == nil {
		b.payloads = make(map[uint32][protocol.PayloadBytes]byte)
	}
	jb.fecBlocks[blockStart] = b
}

func (jb *JitterBuffer) recoverBlockLocked(bs uint32) {
	b, ok := jb.fecBlocks[bs]
	if !ok || !b.hasParity {
		return
	}
	for i := uint32(0); i < protocol.FECBlockSize; i++ {
		seq := bs + i
		if jb.played[seq] {
			continue
		}
		if _, ok := jb.frames[seq]; ok {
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
		jb.frames[seq] = recovered
		b.payloads[seq] = recovered
	}
	jb.fecBlocks[bs] = b
}

func (jb *JitterBuffer) recover(seq uint32) {
	jb.mu.Lock()
	defer jb.mu.Unlock()
	jb.recoverBlockLocked(protocol.BlockStart(seq))
}

func (jb *JitterBuffer) take(seq uint32) ([protocol.PayloadBytes]byte, bool) {
	jb.mu.Lock()
	defer jb.mu.Unlock()
	if jb.played[seq] {
		return [protocol.PayloadBytes]byte{}, false
	}
	payload, ok := jb.frames[seq]
	if !ok {
		return [protocol.PayloadBytes]byte{}, false
	}
	jb.played[seq] = true
	delete(jb.frames, seq)
	return payload, true
}

func playoutDeadline(cfg envcfg.Config, seq uint32) time.Time {
	return cfg.T0Time().Add(time.Duration(cfg.DelayMS)*time.Millisecond +
		time.Duration(seq)*protocol.FrameMS*time.Millisecond)
}

func main() {
	cfg := envcfg.Load()
	if cfg.T0 <= 0 {
		log.Fatal("T0 env var missing or invalid")
	}
	nFrames := cfg.NumFrames()

	mediaConn, err := net.ListenUDP("udp", protocol.MustUDPAddr(protocol.Localhost, protocol.RelayToRecv))
	if err != nil {
		log.Fatalf("bind media: %v", err)
	}
	defer mediaConn.Close()

	playerConn, err := net.DialUDP("udp", nil, protocol.MustUDPAddr(protocol.Localhost, protocol.RecvToPlayer))
	if err != nil {
		log.Fatalf("dial player: %v", err)
	}
	defer playerConn.Close()

	jb := newJitterBuffer()
	go recvLoop(mediaConn, jb)
	go playoutLoop(cfg, jb, playerConn, nFrames)

	end := cfg.T0Time().Add(time.Duration(cfg.DurationS+2) * time.Second)
	for time.Now().Before(end) {
		time.Sleep(100 * time.Millisecond)
	}
}

func recvLoop(conn *net.UDPConn, jb *JitterBuffer) {
	buf := make([]byte, 2048)
	for {
		_ = conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
		n, _, err := conn.ReadFromUDP(buf)
		if err != nil {
			continue
		}

		seq, pktType, _, payload, err := protocol.DecodeHeader(buf[:n])
		if err != nil {
			continue
		}

		switch pktType {
		case protocol.TypeData:
			if len(payload) < protocol.PayloadBytes {
				continue
			}
			var fixed [protocol.PayloadBytes]byte
			copy(fixed[:], payload[:protocol.PayloadBytes])
			jb.insert(seq, fixed)
			jb.recover(seq)

		case protocol.TypeFEC:
			if len(payload) < protocol.PayloadBytes {
				continue
			}
			var parity [protocol.PayloadBytes]byte
			copy(parity[:], payload[:protocol.PayloadBytes])
			jb.ingestFEC(seq, parity)
			for i := uint32(0); i < protocol.FECBlockSize; i++ {
				jb.recover(seq + i)
			}
		}
	}
}

func playoutLoop(cfg envcfg.Config, jb *JitterBuffer, player *net.UDPConn, nFrames int) {
	for seq := uint32(0); seq < uint32(nFrames); seq++ {
		deadline := playoutDeadline(cfg, seq)
		sendAt := deadline.Add(-playoutLeadMS * time.Millisecond)

		if wait := time.Until(sendAt); wait > 0 {
			time.Sleep(wait)
		}

		var payload [protocol.PayloadBytes]byte
		var ok bool
		for !ok && time.Now().Before(deadline) {
			jb.recover(seq)
			payload, ok = jb.take(seq)
			if !ok {
				time.Sleep(1 * time.Millisecond)
			}
		}
		if !ok {
			continue
		}

		if _, err := player.Write(protocol.PackHarnessFrame(seq, payload[:])); err != nil {
			log.Printf("player write: %v", err)
		}
	}
}
