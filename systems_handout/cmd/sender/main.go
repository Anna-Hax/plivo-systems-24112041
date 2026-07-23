package main

import (
	"log"
	"net"
	"sync"
	"time"

	"flakynet/internal/envcfg"
	"flakynet/internal/protocol"
)

const cacheLimit = 25

type frameCache struct {
	mu     sync.Mutex
	frames map[uint32][protocol.PayloadBytes]byte
	order  []uint32
}

type harnessFrame struct {
	seq     uint32
	payload [protocol.PayloadBytes]byte
}

func newFrameCache() *frameCache {
	return &frameCache{
		frames: make(map[uint32][protocol.PayloadBytes]byte),
		order:  make([]uint32, 0, cacheLimit),
	}
}

func (c *frameCache) put(seq uint32, payload [protocol.PayloadBytes]byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.frames[seq]; ok {
		return
	}
	c.frames[seq] = payload
	c.order = append(c.order, seq)
	for len(c.order) > cacheLimit {
		old := c.order[0]
		c.order = c.order[1:]
		delete(c.frames, old)
	}
}

func (c *frameCache) get(seq uint32) ([protocol.PayloadBytes]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.frames[seq]
	return p, ok
}

func main() {
	cfg := envcfg.Load()

	harnessConn, err := net.ListenUDP("udp", protocol.MustUDPAddr(protocol.Localhost, protocol.SourceToSender))
	if err != nil {
		log.Fatalf("bind harness: %v", err)
	}
	defer harnessConn.Close()

	relayConn, err := net.DialUDP("udp", nil, protocol.MustUDPAddr(protocol.Localhost, protocol.SendToRelay))
	if err != nil {
		log.Fatalf("dial relay: %v", err)
	}
	defer relayConn.Close()

	feedbackConn, err := net.ListenUDP("udp", protocol.MustUDPAddr(protocol.Localhost, protocol.RelayToSend))
	if err != nil {
		log.Fatalf("bind feedback: %v", err)
	}
	defer feedbackConn.Close()

	cache := newFrameCache()
	sendCh := make(chan harnessFrame, 32)

	go nackLoop(feedbackConn, relayConn, cache)
	go sendLoop(relayConn, sendCh)

	endTime := time.Now().Add(time.Duration(cfg.DurationS+2) * time.Second)
	harnessLoop(harnessConn, cache, sendCh, endTime)
	close(sendCh)

	time.Sleep(200 * time.Millisecond)
}

func harnessLoop(harnessConn *net.UDPConn, cache *frameCache, sendCh chan<- harnessFrame, endTime time.Time) {
	buf := make([]byte, 2048)
	for time.Now().Before(endTime) {
		_ = harnessConn.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
		n, _, err := harnessConn.ReadFromUDP(buf)
		if err != nil {
			continue
		}

		seq, payload, err := protocol.ParseHarnessFrame(buf[:n])
		if err != nil {
			continue
		}

		var fixed [protocol.PayloadBytes]byte
		copy(fixed[:], payload)
		cache.put(seq, fixed)
		sendCh <- harnessFrame{seq: seq, payload: fixed}
	}
}

func sendLoop(relayConn *net.UDPConn, sendCh <-chan harnessFrame) {
	var blockBuf [protocol.FECBlockSize][protocol.PayloadBytes]byte
	var blockCount int
	var blockStart uint32

	sendFEC := func(nowMs uint32) {
		slices := make([][]byte, protocol.FECBlockSize)
		for i := 0; i < protocol.FECBlockSize; i++ {
			slices[i] = blockBuf[i][:]
		}
		parity := protocol.XORPayloads(slices...)
		fecPkt := protocol.EncodePacket(blockStart, protocol.TypeFEC, nowMs, parity[:])
		_, _ = relayConn.Write(fecPkt)
	}

	for frame := range sendCh {
		nowMs := uint32(time.Now().UnixMilli())
		pkt := protocol.EncodePacket(frame.seq, protocol.TypeData, nowMs, frame.payload[:])
		if _, err := relayConn.Write(pkt); err != nil {
			log.Printf("relay write: %v", err)
		}

		if blockCount == 0 {
			blockStart = protocol.BlockStart(frame.seq)
		}
		if idx := int(frame.seq - blockStart); idx >= 0 && idx < protocol.FECBlockSize {
			blockBuf[idx] = frame.payload
		}
		blockCount++
		if blockCount >= protocol.FECBlockSize {
			sendFEC(nowMs)
			blockCount = 0
		}
	}

	if blockCount > 0 {
		sendFEC(uint32(time.Now().UnixMilli()))
	}
}

func nackLoop(feedbackConn, relayConn *net.UDPConn, cache *frameCache) {
	buf := make([]byte, 2048)
	for {
		_ = feedbackConn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
		n, _, err := feedbackConn.ReadFromUDP(buf)
		if err != nil {
			continue
		}
		_, pktType, _, payload, err := protocol.DecodeHeader(buf[:n])
		if err != nil || pktType != protocol.TypeNACK {
			continue
		}
		missing, err := protocol.DecodeNACK(payload)
		if err != nil {
			continue
		}
		nowMs := uint32(time.Now().UnixMilli())
		for _, seq := range missing {
			if p, ok := cache.get(seq); ok {
				reply := protocol.EncodePacket(seq, protocol.TypeNACKReply, nowMs, p[:])
				_, _ = relayConn.Write(reply)
			}
		}
	}
}
