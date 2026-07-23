package protocol

import (
	"encoding/binary"
	"errors"
	"net"
	"strconv"
)

const (
	FrameMS        = 20
	PayloadBytes   = 160
	HarnessSize    = 4 + PayloadBytes
	HeaderSize     = 9
	Localhost      = "127.0.0.1"
	SourceToSender = 47010
	SendToRelay    = 47001
	RelayToRecv    = 47002
	RecvToRelay    = 47003
	RelayToSend    = 47004
	RecvToPlayer   = 47020
	FECBlockSize   = 4
	MaxNackSeqs    = 16
)

const (
	TypeData      = 0
	TypeFEC       = 1
	TypeNACK      = 2
	TypeNACKReply = 3
)

var ErrShortPacket = errors.New("packet too short")

func MustUDPAddr(host string, port int) *net.UDPAddr {
	addr, err := net.ResolveUDPAddr("udp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		panic(err)
	}
	return addr
}

func ParseHarnessFrame(buf []byte) (seq uint32, payload []byte, err error) {
	if len(buf) < HarnessSize {
		return 0, nil, ErrShortPacket
	}
	seq = binary.BigEndian.Uint32(buf[:4])
	payload = buf[4:HarnessSize]
	return seq, payload, nil
}

func PackHarnessFrame(seq uint32, payload []byte) []byte {
	out := make([]byte, HarnessSize)
	binary.BigEndian.PutUint32(out[:4], seq)
	copy(out[4:], payload)
	return out
}

func EncodePacket(seq uint32, pktType byte, sendTimeMs uint32, payload []byte) []byte {
	out := make([]byte, HeaderSize+len(payload))
	binary.BigEndian.PutUint32(out[0:4], seq)
	out[4] = pktType
	binary.BigEndian.PutUint32(out[5:9], sendTimeMs)
	copy(out[HeaderSize:], payload)
	return out
}

func DecodeHeader(buf []byte) (seq uint32, pktType byte, sendTimeMs uint32, payload []byte, err error) {
	if len(buf) < HeaderSize {
		return 0, 0, 0, nil, ErrShortPacket
	}
	seq = binary.BigEndian.Uint32(buf[0:4])
	pktType = buf[4]
	sendTimeMs = binary.BigEndian.Uint32(buf[5:9])
	payload = buf[HeaderSize:]
	return seq, pktType, sendTimeMs, payload, nil
}

func EncodeNACK(missing []uint32, sendTimeMs uint32) []byte {
	n := len(missing)
	if n > MaxNackSeqs {
		n = MaxNackSeqs
		missing = missing[:n]
	}
	payload := make([]byte, 1+n*4)
	payload[0] = byte(n)
	for i, seq := range missing {
		binary.BigEndian.PutUint32(payload[1+i*4:], seq)
	}
	base := uint32(0)
	if n > 0 {
		base = missing[0]
	}
	return EncodePacket(base, TypeNACK, sendTimeMs, payload)
}

func DecodeNACK(payload []byte) ([]uint32, error) {
	if len(payload) < 1 {
		return nil, ErrShortPacket
	}
	n := int(payload[0])
	if len(payload) < 1+n*4 {
		return nil, ErrShortPacket
	}
	out := make([]uint32, n)
	for i := 0; i < n; i++ {
		out[i] = binary.BigEndian.Uint32(payload[1+i*4:])
	}
	return out, nil
}

func BlockStart(seq uint32) uint32 {
	return seq - (seq % FECBlockSize)
}

func XORPayloads(payloads ...[]byte) [PayloadBytes]byte {
	var out [PayloadBytes]byte
	for _, p := range payloads {
		for i := 0; i < PayloadBytes && i < len(p); i++ {
			out[i] ^= p[i]
		}
	}
	return out
}
