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
		port:     port,
		PeerID:   peerId,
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
// If successfull will attempt a bittorrent handshake
// And if that is succesfull will return the tcp conn object
func (peer Peer) PeerHandshakeProtocol(infoHash [20]byte, clientID [20]byte, pieceCount uint32) (PeerConn, error) {
	if len(peer.IP()) == 0 || peer.Port() == 0 {
		return PeerConn{}, ErrMalformedPeer(peer.Address())
	}

	// Build initial handshake message.
	initHandshakeMsg := NewBitTorrentProtocolHandshake(infoHash, clientID)
	handshakeBytes := initHandshakeMsg.SerializePeerHandshake()

	// Establish TCP connection with a 5-second timeout.
	conn, err := net.DialTimeout("tcp", peer.Address(), 5*time.Second)
	if err != nil {
		return PeerConn{}, ErrFailedToConnectToPeer(peer.Address(), err)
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
		return PeerConn{}, ErrFailedToSetHandshakeWriteDeadline(err)
	}

	_, err = conn.Write(handshakeBytes)
	if err != nil {
		return PeerConn{}, ErrFailedToSendHandshake(err)
	}

	// read exactly 68 bytes for the peer handshake.
	var response [68]byte

	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return PeerConn{}, ErrFailedToSetHandshakeReadDeadline(err)
	}

	_, err = io.ReadFull(conn, response[:])
	if err != nil {
		return PeerConn{}, ErrFailedToReadPeerHandshake(err)
	}

	// Deserialize handshake.
	peerHandshakeResponse, err := DeserializePeerHandshake(response)
	if err != nil {
		return PeerConn{}, ErrFailedToDeserializePeerHandshake(err)
	}

	// Validate info hash.
	if peerHandshakeResponse.InfoHash != infoHash {
		return PeerConn{}, ErrIncorrectInfoHash(infoHash, peerHandshakeResponse.InfoHash)
	}

	// Convert connection to TCP connection.
	tcpConn, ok := conn.(*net.TCPConn)
	if !ok {
		return PeerConn{}, ErrExpectedTCPConn(conn)
	}

	// Clear deadlines so subsequent peer communication isn't affected.
	if err := tcpConn.SetDeadline(time.Time{}); err != nil {
		return PeerConn{}, ErrFailedToClearConnectionDeadlines(err)
	}

	success = true
	return MakePeerConn(peer, tcpConn, pieceCount), nil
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
		return nil, ErrInvalidHandshakeLength(msg.StrLen)
	}

	if msg.ProtocolName != "BitTorrent protocol" {
		return nil, ErrInvalidProtocolName(msg.ProtocolName)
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
// when sent it looks like:
//
// 0            4           5                     N
// ================================================
// ||  4 BYTES ||  1 BYTE  ||      N BYTES       ||
// ================================================
// ||  LENGTH  ||    ID    ||      PAYLOAD       ||
// ================================================
//
// for simplicity within the struct length is ommited, however
// is present when deserialized and validated when serialized
type Message struct {
	ID      messageID
	Payload []byte
}

// validateMessage checks payload lengths for the torrent's piece count.
func (m Message) validateMessage(pieceCount uint32) error {
	switch m.ID {
	case MsgChoke, MsgUnchoke, MsgInterested, MsgNotInterested:
		if len(m.Payload) != 0 {
			return ErrMessageContainsPaylod
		}
	case MsgHave:
		if len(m.Payload) != 4 {
			return ErrHaveMessageDoesNotHaveLengthFourPayload
		}
	case MsgBitfield:
		expectedLength := (uint64(pieceCount) + 7) / 8
		if uint64(len(m.Payload)) != expectedLength {
			return ErrBitfieldMessageInvalidPayloadLength
		}
	case MsgRequest:
		if len(m.Payload) != 12 {
			return ErrRequestMessageInvalidPayloadLength
		}
	case MsgCancel:
		if len(m.Payload) != 12 {
			return ErrCancelMessageInvalidPayloadLength
		}
	case MsgPiece:
		if len(m.Payload) < 9 {
			return ErrPieceMessagePayloadTooSmall
		}
	default:
		return ErrMessageIDIsNotValid
	}

	return nil
}

// deserializes a message struct into a binary blob
// that has 4 bytes for length followed by 1 byte ID
// and N bytes of payload data
// pieceCount is the torrent's total number of pieces, used to validate bitfield size.
func (m Message) Deserialize(pieceCount uint32) ([]byte, error) {
	if err := m.validateMessage(pieceCount); err != nil {
		return nil, err
	}

	lengthHeader := uint32(len(m.Payload) + 1) // length for entire packet

	// create packet + 4 since we include length header here
	deserializedMessage := make([]byte, lengthHeader+4)

	// bytes 0->4 length header (uint32)
	binary.BigEndian.PutUint32(deserializedMessage[:4], lengthHeader)

	// bytes 4->5 ID (message ID)
	deserializedMessage[4] = byte(m.ID)

	// bytes 5+ -> Payload
	copy(deserializedMessage[5:], m.Payload)

	return deserializedMessage, nil
}

// Serializes byte data into a valid peer message
// struct, validates length and returns serialization errors
// pieceCount is the torrent's total number of pieces, used to validate bitfield size.
func SerializePeerMessage(messageBlob []byte, pieceCount uint32) (Message, error) {
	if len(messageBlob) < 5 {
		return Message{}, ErrPeerMessageIsTooSmall
	}
	// check length header
	lengthHeader := binary.BigEndian.Uint32(messageBlob[:4])

	if uint64(lengthHeader)+4 != uint64(len(messageBlob)) {
		return Message{}, ErrMessageLenIsNotAsAdvertised
	}

	msgID := messageID(messageBlob[4])

	msgPayload := make([]byte, len(messageBlob)-5)
	copy(msgPayload, messageBlob[5:])

	recievedMessage := Message{
		ID:      msgID,
		Payload: msgPayload,
	}

	if err := recievedMessage.validateMessage(pieceCount); err != nil {
		return Message{}, err
	}
	return recievedMessage, nil
}

// PeerConn represents and manages the actual connection from a peer to another peer
// connection must already be established
type PeerConn struct {
	peer        Peer
	conn        net.Conn
	sendChannel chan Message
	bitfield    Bitfield
	AmChoked    bool
	IsChoked    bool
	sendQueue   chan []byte // maybe a string?
	pieceCount  uint32
}

// client shared state that should always be thread safe!!
type ClientSharedState struct {
	wantQueue chan uint // piece index
	bitfield  Bitfield
	mutex     sync.Mutex
}

func MakePeerConn(peer Peer, conn net.Conn, pieceCount uint32) PeerConn {
	return PeerConn{
		peer:        peer,
		conn:        conn,
		sendChannel: make(chan Message),
		AmChoked:    true,
		IsChoked:    true,
		bitfield:    Bitfield{},
		pieceCount:  pieceCount,
	}
}

func (pc PeerConn) StartLoop(bitfield Bitfield) {
	defer pc.conn.Close() // close conn after loop ends

	// send initial bitfield state
	bitfieldMsg := Message{
		ID:      MsgBitfield,
		Payload: []byte(bitfield),
	}
	pc.SendMessage(bitfieldMsg)
	wg := sync.WaitGroup{}

	wg.Go(pc.readLoop)
	wg.Go(pc.writeLoop)

	wg.Wait()
}

func (pc PeerConn) SendMessage(message Message) error {
	msgBinary, err := message.Deserialize(pc.pieceCount)

	if err != nil {
		return err
	}

	bytesWritten, err := pc.conn.Write(msgBinary)

	if err != nil {
		return err
	}

	if bytesWritten != len(msgBinary) {
		return ErrShortWrite
	}

	return nil

}

// TODO:
// ignore keepalive (0x00_00_00_00)
func (pc PeerConn) readLoop() {
	var header [4]byte
	MAX_LENGTH := uint32(24*1028+7)
	for {
		// read header length first to determine buffer length
		_, err := io.ReadFull(pc.conn, header[:])

		if err != nil {
			fmt.Printf("[ERROR] read error, unable to read message recieved from peer\n")
			return
		}

		messageLength := binary.BigEndian.Uint32(header[:])

		if messageLength >= MAX_LENGTH {
			fmt.Printf("[ERROR] header length is too large, refusing")
			return
		}

		buf := make([]byte, messageLength)

		n, err := io.ReadFull(pc.conn, buf)

		if err != nil {
			fmt.Printf("[ERROR] read error, unable to read message recieved from peer (after reading length header)\n")
			return
		}

		if n != int(messageLength) {
			fmt.Printf("%+v\n", ErrMessageLenIsNotAsAdvertised)
			return
		}

		message, err := SerializePeerMessage(append(header[:], buf...), pc.pieceCount)

		if err != nil {
			fmt.Printf("[ERROR] %+v\n", ErrMessageLenIsNotAsAdvertised)
			return
		}

		handleMessage(message)
	}
}

func handleMessage(message Message) {

}

// waits for messages to appear in the send chan, deques it
// deserializes the message and sends it to the peer
// should run on another routine other than the main and read
func (pc PeerConn) writeLoop() {
	for {
		message := <-pc.sendChannel
		pc.SendMessage(message)
	}

}
