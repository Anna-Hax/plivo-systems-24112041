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

type JitterBuffer struct {
	mu     sync.Mutex
	frames map[uint32][protocol.PayloadBytes]byte
	played map[uint32]bool
}

func newJitterBuffer() *JitterBuffer {
	return &JitterBuffer{
		frames: make(map[uint32][protocol.PayloadBytes]byte),
		played: make(map[uint32]bool),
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
		if err != nil || pktType != protocol.TypeData {
			continue
		}
		if len(payload) < protocol.PayloadBytes {
			continue
		}

		var fixed [protocol.PayloadBytes]byte
		copy(fixed[:], payload[:protocol.PayloadBytes])
		jb.insert(seq, fixed)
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
