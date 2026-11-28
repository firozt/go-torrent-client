// Package peers contains peer struct and the only way of instantiating it via Make function, that validates
package peers

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"time"
)

// Peer represents a Peer recieved from a tracking serverm
// Note that PeerID may be empty given that they have not yet
// displayed this information, typically when tracking server returns a response
// more information can be found on https://www.bittorrent.org/beps/bep_0003.html
type Peer struct {
	ipv4Addr net.IP
	port     uint16
	PeerID   [20]byte
}

// ErrInvalidPeerBlob occurs when raw peer blob data is malformed
var ErrInvalidPeerBlob = fmt.Errorf("invalid Peer Blob")

// MakePeer parses a binary blob representing a list of peers.
// Each peer is represented by 6 bytes in the following format:
//
// Bytes 0–3: IPv4 address (network order / big-endian)
// Bytes 4–5: TCP port (network order / big-endian)
//
// Example memory layout for one peer:
//
// | byte0 | byte1 | byte2 | byte3 | byte4 | byte5 |
// |---------------IP--------------|-----Port------|
//
// MakePeers returns a slice of Peer structs parsed from the blob.
func MakePeer(peerBlob []byte) ([]Peer, error) {
	peerBlobSize := 6
	portOffset := 4

	// blob must be a multiple of 6
	if len(peerBlob)%peerBlobSize != 0 {
		return nil, ErrInvalidPeerBlob
	}

	res := make([]Peer, len(peerBlob)/peerBlobSize)
	insertPos := 0

	for i := range len(res) {
		startIdx := peerBlobSize * i
		// account for network byte order
		res[insertPos] = Peer{
			ipv4Addr: net.IP(peerBlob[startIdx : startIdx+portOffset]),
			port:     binary.BigEndian.Uint16(peerBlob[startIdx+portOffset : startIdx+peerBlobSize]),
		}

		insertPos++
	}
	return res, nil
}

// directly create a peer ignoring all restraints
// used mostly for tests
// WARNING: USE AT YOUR OWN DISCREATION, WILL MOST LIKELY CAUSE ISSUES
func NewPeer(ip net.IP, port uint16, peerId [20]byte) Peer {
	return Peer{
		ipv4Addr: ip,
		port: port,
		PeerID: peerId,
	}
}

func (p Peer) IP() net.IP {
	return p.ipv4Addr
}

func (p Peer) Port() uint16 {
	return p.port
}

func (p Peer) Address() string {
	return p.ipv4Addr.String() + ":" + strconv.Itoa(int(p.port))
}

// PeerHandshake represents the handshake message exchanged between peers
// when a connection is first established. It must be the first message
// sent by both sides of the connection. The handshake is 68 bytes total.
// See: https://www.bittorrent.org/beps/bep_0003.html
type PeerHandshake struct {
	// The size of the string that depicts the protocol name
	// For BitTorrent this is alway 19
	StrLen uint8
	// The protocol identifier string
	// For the BitTorrent Protocol this is always 'BitTorrent Protocol'
	ProtocolName string
	// Reserved bytes, should be all 0x00's
	Reserved [8]byte
	// InfoHash of the torrentfile that both wanting to upload/download
	InfoHash [20]byte
	// Client Peer identifier
	PeerID [20]byte
}

func NewBitTorrentProtocolHandshake(infoHash, peerID [20]byte) *PeerHandshake {
	return &PeerHandshake{
		StrLen:       19,
		ProtocolName: "BitTorrent protocol",
		Reserved:     [8]byte{},
		InfoHash:     infoHash,
		PeerID:       peerID,
	}
}


// PeerHandshakeProtocol attempts to establish a connection to a peer using
// the BitTorrent peer wire protocol over TCP.
func (peer Peer) PeerHandshakeProtocol(infoHash [20]byte, clientID [20]byte) (*net.TCPConn, error) {
	if len(peer.IP()) == 0 || peer.Port() == 0 {
		return nil, fmt.Errorf("peer is malformed - %s", peer.Address())
	}

	// Build initial handshake message.
	initHandshakeMsg := NewBitTorrentProtocolHandshake(infoHash,clientID)
	handshakeBytes := initHandshakeMsg.SerializePeerHandshake()

	// Establish TCP connection with a 5-second timeout.
	conn, err := net.DialTimeout("tcp", peer.Address(), 5*time.Second)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to peer: %w", err)
	}

	// Ensure connection is closed if anything fails.
	success := false
	defer func() {
		if !success {
			conn.Close()
		}
	}()

	// Send initial handshake.
	if err := conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return nil, fmt.Errorf("failed to set handshake write deadline: %w", err)
	}

	_, err = conn.Write(handshakeBytes)
	if err != nil {
		return nil, fmt.Errorf("failed to send handshake: %w", err)
	}

	// Read exactly 68 bytes for the peer handshake.
	var response [68]byte

	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return nil, fmt.Errorf("failed to set handshake read deadline: %w", err)
	}

	_, err = io.ReadFull(conn, response[:])
	if err != nil {
		return nil, fmt.Errorf("failed to read peer handshake: %w", err)
	}

	// Deserialize handshake.
	peerHandshakeResponse, err := DeserializePeerHandshake(response)
	if err != nil {
		return nil, fmt.Errorf("failed to deserialize peer handshake: %w", err)
	}

	// Validate info hash.
	if peerHandshakeResponse.InfoHash != infoHash {
		return nil, fmt.Errorf(
			"peer returned incorrect infohash: expected %x, got %x",
			infoHash,
			peerHandshakeResponse.InfoHash,
		)
	}

	// Convert connection to TCP connection.
	tcpConn, ok := conn.(*net.TCPConn)
	if !ok {
		return nil, fmt.Errorf("expected *net.TCPConn, got %T", conn)
	}

	// Clear deadlines so subsequent peer communication isn't affected.
	if err := tcpConn.SetDeadline(time.Time{}); err != nil {
		return nil, fmt.Errorf("failed to clear connection deadlines: %w", err)
	}

	success = true
	return tcpConn, nil
}


// SerializePeerHandshake builds the message defined in the bittorrent spec for initialising a peer connection
// message structure -> <strlen uint8><pstr 19byte><reserved 8 bytes><info_hash 20 bytes><peer_id 20 bytes>
func (p PeerHandshake) SerializePeerHandshake() []byte {
	PEER_HANDSHAKE_MSG_LENGTH := 68
	buf := make([]byte, PEER_HANDSHAKE_MSG_LENGTH)

	buf[0] = p.StrLen // 19 in hex
	copy(buf[1:], []byte(p.ProtocolName))
	copy(buf[20:], p.Reserved[:])
	copy(buf[28:], p.InfoHash[:])
	copy(buf[48:], p.PeerID[:])

	return buf
}

// DeserializePeerHandshake takes the raw message from a client and parses it into a PeerHandshake struct
// if the struct does not follow the bittorrent protocol for this message an error is returned
func DeserializePeerHandshake(raw [68]byte) (*PeerHandshake, error) {
	// make message

	var infoHash [20]byte
	var peerID [20]byte
	var Reserved [8]byte

	copy(Reserved[:], raw[20:28]) // reserved bytes
	copy(infoHash[:], raw[28:48]) // info hash
	copy(peerID[:], raw[48:])     // peerid

	msg := PeerHandshake{
		StrLen:       uint8(raw[0]),
		ProtocolName: string(raw[1:20]),
		Reserved:     Reserved,
		InfoHash:     infoHash,
		PeerID:       peerID,
	}

	// validate fields
	if msg.StrLen != 19 {
		return nil, fmt.Errorf("field StrLen is not 19 instead %d", msg.StrLen)
	}

	if msg.ProtocolName != "BitTorrent protocol" {
		return nil, fmt.Errorf("protocol name is not 'BitTorrent protocol' instead is %s", msg.ProtocolName)
	}

	return &msg, nil
}

type messageID uint8

const (
	MsgChoke         messageID = 0
	MsgUnchoke       messageID = 1
	MsgInterested    messageID = 2
	MsgNotInterested messageID = 3
	MsgHave          messageID = 4
	MsgBitfield      messageID = 5
	MsgRequest       messageID = 6
	MsgPiece         messageID = 7
	MsgCancel        messageID = 8
)

// We need to create a bitfield datastructure, golang only goes down to bytes
// so we need to create some abstraction here to handle that
type Bitfield []byte // alias type

func (bf Bitfield) HasPiece(index int) bool {
    byteIndex := index / 8
    offset := index % 8
    return bf[byteIndex]>>(7-offset)&1 != 0
}

// SetPiece sets a bit in the bitfield
func (bf Bitfield) SetPiece(index int) {
    byteIndex := index / 8
    offset := index % 8
    bf[byteIndex] |= 1 << (7 - offset)
}

// Message represents a message that is sent/recieved during p2p communications
type Message struct {
	ID      messageID
	Payload []byte
}

// PeerConn represents and manages the actual connection from a peer to another peer
// connection must already be established
type PeerConn struct {
	peer        Peer
	conn        net.Conn
	sendChannel chan Message
	bitfield    Bitfield // wrapper for []byte
	AmChoked    bool
	IsChoked    bool
	sendQueue chan []byte // maybe a string?
}

// client shared state that should always be thread safe!!
type ClientSharedState struct {
	wantQueue chan uint // piece index	
	bitfield Bitfield
	mutex sync.Mutex
}

func MakePeerConn(peer Peer, conn net.Conn) *PeerConn {
	return &PeerConn{
		peer:        peer,
		conn:        conn,
		sendChannel: make(chan Message),
		AmChoked:    true,
		IsChoked:    true,
		bitfield: Bitfield{},
	}
}


func (pc PeerConn) StartLoop() {
	defer pc.conn.Close() // close conn after loop ends

	wg := sync.WaitGroup{}

	wg.Go(pc.readLoop)
	wg.Go(pc.writeLoop)

	wg.Wait()
}

func (pc PeerConn) readLoop() {

}

func (pc PeerConn) writeLoop() {

}



