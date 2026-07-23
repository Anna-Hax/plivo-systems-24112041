package main

import (
	"log"
	"net"
	"time"

	"flakynet/internal/envcfg"
	"flakynet/internal/protocol"
)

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

	buf := make([]byte, 2048)
	endTime := time.Now().Add(time.Duration(cfg.DurationS+2) * time.Second)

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

		nowMs := uint32(time.Now().UnixMilli())
		pkt := protocol.EncodePacket(seq, protocol.TypeData, nowMs, fixed[:])
		if _, err := relayConn.Write(pkt); err != nil {
			log.Printf("relay write: %v", err)
		}

		if blockCount == 0 {
			blockStart = protocol.BlockStart(seq)
		}
		if idx := int(seq - blockStart); idx >= 0 && idx < protocol.FECBlockSize {
			blockBuf[idx] = fixed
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
