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

		sendTimeMs := uint32(time.Now().UnixMilli())
		pkt := protocol.EncodePacket(seq, protocol.TypeData, sendTimeMs, payload)
		if _, err := relayConn.Write(pkt); err != nil {
			log.Printf("relay write: %v", err)
		}
	}
}
