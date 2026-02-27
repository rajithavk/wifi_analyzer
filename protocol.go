package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"time"
)

const (
	// Magic bytes "WIFI" as uint32
	ProtocolMagic   uint32 = 0x57494649
	ProtocolVersion uint8  = 1

	// Packet types
	PacketTypeProbe uint8 = 1
	PacketTypeEcho  uint8 = 2

	// Fixed packet size in bytes
	PacketSize = 40

	// Default settings
	DefaultPort     = 9999
	DefaultRate     = 10 // packets per second
	DefaultInterval = 100 * time.Millisecond

	// Loss detection window — packets older than this are considered lost
	ReceiveWindow = 2 * time.Second
)

// Packet represents a probe/echo packet on the wire.
// Wire format (40 bytes, big-endian):
//
//	[0:4]   Magic      uint32
//	[4]     Version    uint8
//	[5]     Type       uint8  (1=Probe, 2=Echo)
//	[6:8]   Reserved   2 bytes
//	[8:16]  SeqNum     uint64
//	[16:24] SendTimeNs int64  (sender's UnixNano timestamp)
//	[24:32] RecvTimeNs int64  (server receive time, only set in Echo)
//	[32:40] Padding    8 bytes
type Packet struct {
	Magic      uint32
	Version    uint8
	Type       uint8
	SeqNum     uint64
	SendTimeNs int64
	RecvTimeNs int64 // server-side receive timestamp (Echo only)
}

// Marshal serializes a Packet into a 40-byte wire format.
func (p *Packet) Marshal() []byte {
	buf := make([]byte, PacketSize)
	binary.BigEndian.PutUint32(buf[0:4], p.Magic)
	buf[4] = p.Version
	buf[5] = p.Type
	// buf[6:8] reserved
	binary.BigEndian.PutUint64(buf[8:16], p.SeqNum)
	binary.BigEndian.PutUint64(buf[16:24], uint64(p.SendTimeNs))
	binary.BigEndian.PutUint64(buf[24:32], uint64(p.RecvTimeNs))
	// buf[32:40] padding
	return buf
}

// Unmarshal deserializes a 40-byte buffer into a Packet.
func Unmarshal(data []byte) (*Packet, error) {
	if len(data) < PacketSize {
		return nil, fmt.Errorf("packet too short: %d bytes (need %d)", len(data), PacketSize)
	}
	magic := binary.BigEndian.Uint32(data[0:4])
	if magic != ProtocolMagic {
		return nil, errors.New("invalid magic bytes")
	}
	version := data[4]
	if version != ProtocolVersion {
		return nil, fmt.Errorf("unsupported protocol version: %d", version)
	}
	return &Packet{
		Magic:      magic,
		Version:    version,
		Type:       data[5],
		SeqNum:     binary.BigEndian.Uint64(data[8:16]),
		SendTimeNs: int64(binary.BigEndian.Uint64(data[16:24])),
		RecvTimeNs: int64(binary.BigEndian.Uint64(data[24:32])),
	}, nil
}

// NewProbe creates a new probe packet with the given sequence number.
func NewProbe(seq uint64) *Packet {
	return &Packet{
		Magic:      ProtocolMagic,
		Version:    ProtocolVersion,
		Type:       PacketTypeProbe,
		SeqNum:     seq,
		SendTimeNs: time.Now().UnixNano(),
	}
}

// ToEcho converts a received Probe into an Echo packet, stamping server receive time.
func (p *Packet) ToEcho(serverRecvTime time.Time) *Packet {
	return &Packet{
		Magic:      ProtocolMagic,
		Version:    ProtocolVersion,
		Type:       PacketTypeEcho,
		SeqNum:     p.SeqNum,
		SendTimeNs: p.SendTimeNs, // preserve original send time for RTT
		RecvTimeNs: serverRecvTime.UnixNano(),
	}
}
