// peer mock tests

// This file runs tests for the peer communication side of the protocol
// does not include bencode tests, those tests are located
// at `BencodeParser_test.go` within the bencode package
//
// this test file creates a tcp listener that accepts a connection
// on localhost. It then mimics what a peer would do and validate
// correct or incorrect responses for both happy and unhappy paths

package peers

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"reflect"
	"testing"
	"time"

	utils "github.com/firozt/go-torrent/src/internal/Utils"
)

// helpers

var LOCAL_IP string = "127.0.0.1"
var LOCAL_PORT uint16 = 0

// attatchClient sets up a local listener and returns its peer address.
func attatchClient(T *testing.T) (*net.TCPListener, Peer) {
	T.Helper()
	fmt.Printf("[TEST] setting up listener for %s\n", T.Name())

	// setup connection for test client to connect to
	listener, err := net.ListenTCP("tcp", &net.TCPAddr{
		IP:   net.ParseIP("127.0.0.1"),
		Port: 0,
	})

	if err != nil {
		T.Fatal(err)
	}
	T.Cleanup(func() { listener.Close() })
	fmt.Printf("[TEST] listening on %s\n", listener.Addr().String())

	if err := listener.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		T.Fatal(err)
	}

	port := uint16(listener.Addr().(*net.TCPAddr).Port)
	peer := NewPeer(net.ParseIP(LOCAL_IP), port, [20]byte{})
	return listener, peer
}

func SetupPeerHandshake(T *testing.T, infohash [20]byte, clientId [20]byte, pieceCount uint32) (net.Conn, chan error) {
	T.Helper()

	listener, peer := attatchClient(T)
	result := make(chan error, 1) // results from tested function goes here

	// attempt to connect to test client on another thread
	go func() {
		pc, err := peer.PeerHandshakeProtocol(infohash, clientId, pieceCount)
		result <- err

		if pc.conn != nil {
			pc.conn.Close()
		}

	}()

	// accept connection
	fmt.Printf("[TEST] awaiting connection...\n")
	conn, err := listener.Accept()
	if err != nil {
		T.Fatal(err)
	}
	fmt.Printf("[TEST] connection established with %s\n", conn.RemoteAddr().String())

	T.Cleanup(func() { conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		T.Fatal(err)
	}

	T.Cleanup(func() { conn.Close() })
	return conn, result

}

// checks that the initial peer hello message is correct
func verifyPeerHello(message [68]byte, infohash [20]byte, clientId [20]byte) error {
	if message[0] != 19 || string(message[1:20]) != "BitTorrent protocol" {
		return fmt.Errorf("unexpected handshake protocol: %q\n", message[:20])
	}
	if !bytes.Equal(message[28:48], infohash[:]) {
		return fmt.Errorf("unexpected info hash: %x\n", message[28:48])
	}
	if !bytes.Equal(message[48:68], clientId[:]) {
		return fmt.Errorf("unexpected client peer ID: %x\n", message[48:68])
	}

	return nil

}

// ============================= TESTS ============================= //

// ==============================================================
//                  PeerHandshakeProtocol tests
// ==============================================================

func TestPeerHandshakeMocked_HappyPath(T *testing.T) {
	// setup state
	infohash := utils.HexStrToInfoHash("dd8255ecdc7ca55fb0bbf81323d87062db1f6d1c")
	clientID := utils.Random20Bytes()
	const pieceCount uint32 = 10

	conn, result := SetupPeerHandshake(T, infohash, clientID, pieceCount)

	// test logic

	var request [68]byte
	if _, err := io.ReadFull(conn, request[:]); err != nil {
		T.Fatal(err)
	}

	if err := verifyPeerHello(request, infohash, clientID); err != nil {
		T.Fatal(err)
	}

	fmt.Printf("[TEST] validated client handshake\n")

	// The fake peer replies with the same info hash and its own peer ID.
	response := request
	remoteID := [20]byte{1, 2, 3}
	copy(response[48:], remoteID[:])
	fmt.Printf("[TEST] sending valid handshake reply\n")
	if _, err := io.Copy(conn, bytes.NewReader(response[:])); err != nil {
		T.Fatal(err)
	}

	select {
	case err := <-result:
		if err != nil {
			T.Fatalf("handshake failed: %v", err)
		}
		fmt.Printf("[TEST] client completed handshake successfully\n")
	case <-time.After(2 * time.Second):
		T.Fatal("timed out waiting for client handshake to finish")
	}
}

func TestPeerHandshakeMocked_InvalidReply(T *testing.T) {
	// setup
	infohash := [20]byte{1, 2, 3}
	clientID := utils.Random20Bytes()
	const pieceCount uint32 = 10
	conn, result := SetupPeerHandshake(T, infohash, clientID, pieceCount)

	// test logic
	var request [68]byte
	if _, err := io.ReadFull(conn, request[:]); err != nil {
		T.Fatal(err)
	}

	if err := verifyPeerHello(request, infohash, clientID); err != nil {
		T.Fatal(err)
	}

	// Reply with a complete handshake for a different torrent.
	response := request
	response[28] ^= 0xff
	fmt.Printf("[TEST] sending invalid handshake reply with incorrect info hash\n")
	if _, err := io.Copy(conn, bytes.NewReader(response[:])); err != nil {
		T.Fatal(err)
	}

	select {
	case err := <-result:
		if err == nil {
			T.Fatal("expected the client to reject the incorrect info hash")
		}
		if !errors.Is(err, ErrIncorrectInfoHashMsg) {
			T.Fatalf("expected an info hash validation error, got: %v", err)
		}
		fmt.Printf("[TEST] client rejected invalid reply: %v\n", err)
	case <-time.After(2 * time.Second):
		T.Fatal("timed out waiting for the client to reject the reply")
	}

	// connection must be closed
	var extra [1]byte
	if n, err := conn.Read(extra[:]); n != 0 || err != io.EOF {
		T.Fatalf("expected the client to close the connection: read %d bytes, error %v", n, err)
	}
	fmt.Printf("[TEST] confirmed client closed the connection\n")
}

func TestPeerHandshakeMocked_MalformedPeerHandhsakeRecieved(T *testing.T) {
	// setup
	infohash := [20]byte{1, 2, 3}
	clientID := utils.Random20Bytes()
	const pieceCount uint32 = 10
	conn, result := SetupPeerHandshake(T, infohash, clientID, pieceCount)

	var request [68]byte
	if _, err := io.ReadFull(conn, request[:]); err != nil {
		T.Fatal(err)
	}

	if err := verifyPeerHello(request, infohash, clientID); err != nil {
		T.Fatal(err)
	}

	// test logic

	// invert all bits (garbage response)
	response := request
	for i := range response {
		response[i] = ^response[i]
	}

	fmt.Printf("[TEST] sending malformed response\n")
	if _, err := io.Copy(conn, bytes.NewReader(response[:])); err != nil {
		T.Fatal(err)
	}

	select {
	case err := <-result:
		if !errors.Is(err, ErrFailedToDeserializePeerHandshakeMsg) {
			T.Fatalf("expected a handshake deserialization error, got: %v", err)
		}
		if !errors.Is(err, ErrInvalidHandshakeLengthMsg) {
			T.Fatalf("expected an invalid handshake length error, got: %v", err)
		}
		T.Logf("client rejected malformed handshake: %v", err)
	case <-time.After(2 * time.Second):
		T.Fatal("timed out waiting for handshake rejection")
	}
}

// ==============================================================
//                    MakePeer tests
// ==============================================================

func TestMakePeer(t *testing.T) {

	type TestCase struct {
		testname    string
		input       []byte
		expected    []Peer
		expectedErr error
	}

	testcases := []TestCase{
		{
			testname: "sanity check",
			input: []byte{
				0x7F, 0x00, 0x00, 0x01, 0x1A, 0xE1,
				0xC0, 0xA8, 0x01, 0x0A, 0xC8, 0xD5,
				0x08, 0x08, 0x08, 0x08, 0x00, 0x35,
			},
			expected: []Peer{
				{ipv4Addr: net.IP([]byte{0x7F, 0x00, 0x00, 0x01}), port: 6881},
				{ipv4Addr: net.IP([]byte{0xC0, 0xA8, 0x01, 0x0A}), port: 51413},
				{ipv4Addr: net.IP([]byte{0x08, 0x08, 0x08, 0x08}), port: 53},
			},
			expectedErr: nil,
		},
		{
			testname: "valid single peer",
			input: []byte{
				0xAC, 0x10, 0x00, 0x02, 0x1F, 0x90, // 172.16.0.2:8080
			},
			expected: []Peer{
				{ipv4Addr: net.IP([]byte{0xAC, 0x10, 0x00, 0x02}), port: 8080},
			},
			expectedErr: nil,
		},
		{
			testname: "invalid incomplete peer",
			input: []byte{
				0x7F, 0x00, 0x00, 0x01, 0x1A, // only 5 bytes instead of 6
			},
			expected:    nil,
			expectedErr: ErrInvalidPeerBlob,
		},
		{
			testname:    "valid empty blob",
			input:       []byte{},
			expected:    []Peer{},
			expectedErr: nil,
		},
		{
			testname: "invalid length not multiple of 6",
			input: []byte{
				0x7F, 0x00, 0x00, 0x01, 0x1A, 0xE1, // one full peer
				0xC0, 0xA8, 0x01, // only 3 bytes → incomplete second peer
			},
			expected:    nil,
			expectedErr: ErrInvalidPeerBlob,
		},
	}

	for _, tc := range testcases {
		t.Run(tc.testname, func(t *testing.T) {
			got, gotErr := MakePeer(tc.input)

			if !errors.Is(gotErr, tc.expectedErr) {
				t.Fatalf("expected error %v, got: %v", tc.expectedErr, gotErr)
			}

			if !reflect.DeepEqual(got, tc.expected) {
				t.Errorf("Got and wanted are not equal\nGOT:%v\nWANTED:\n%v\n", got, tc.expected)
			}
		})
	}
}

// ==============================================================
//                    Serializing Tests
// ==============================================================

func TestSerialize(t *testing.T) {
	type TestCase struct {
		testname string
		input    PeerHandshake
		expected [68]byte
	}

	testcases := []TestCase{
		{
			testname: "empty handshake",
			input:    PeerHandshake{},
			expected: [68]byte{},
		},

		{
			testname: "standard handshake zeros",
			input: PeerHandshake{
				StrLen:       19,
				ProtocolName: "BitTorrent protocol",
			},
			expected: [68]byte{
				19,
				'B', 'i', 't', 'T', 'o', 'r', 'r', 'e', 'n', 't', ' ',
				'p', 'r', 'o', 't', 'o', 'c', 'o', 'l',
				0, 0, 0, 0, 0, 0, 0, 0,
				0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
				0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
				0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
				0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
			},
		},

		{
			testname: "reserved bits set",
			input: PeerHandshake{
				StrLen:       19,
				ProtocolName: "BitTorrent protocol",
				Reserved:     [8]byte{1, 2, 3, 4, 5, 6, 7, 8},
			},
			expected: [68]byte{
				19,
				'B', 'i', 't', 'T', 'o', 'r', 'r', 'e', 'n', 't', ' ',
				'p', 'r', 'o', 't', 'o', 'c', 'o', 'l',
				1, 2, 3, 4, 5, 6, 7, 8,
				0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
				0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
				0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
				0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
			},
		},

		{
			testname: "infohash filled",
			input: PeerHandshake{
				StrLen:       19,
				ProtocolName: "BitTorrent protocol",
				InfoHash: [20]byte{
					1, 2, 3, 4, 5, 6, 7, 8, 9, 10,
					11, 12, 13, 14, 15, 16, 17, 18, 19, 20,
				},
			},
			expected: [68]byte{
				19,
				'B', 'i', 't', 'T', 'o', 'r', 'r', 'e', 'n', 't', ' ',
				'p', 'r', 'o', 't', 'o', 'c', 'o', 'l',
				0, 0, 0, 0, 0, 0, 0, 0,
				1, 2, 3, 4, 5, 6, 7, 8, 9, 10,
				11, 12, 13, 14, 15, 16, 17, 18, 19, 20,
				0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
				0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
			},
		},

		{
			testname: "peer id ascii",
			input: PeerHandshake{
				StrLen:       19,
				ProtocolName: "BitTorrent protocol",
				PeerID: [20]byte{
					'-', 'G', 'O', '0', '0', '0', '1', '-',
					'1', '2', '3', '4', '5', '6', '7', '8',
					'9', '0', 'A', 'B',
				},
			},
			expected: [68]byte{
				19,
				'B', 'i', 't', 'T', 'o', 'r', 'r', 'e', 'n', 't', ' ',
				'p', 'r', 'o', 't', 'o', 'c', 'o', 'l',
				0, 0, 0, 0, 0, 0, 0, 0,
				0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
				0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
				'-', 'G', 'O', '0', '0', '0', '1', '-',
				'1', '2', '3', '4', '5', '6', '7', '8',
				'9', '0', 'A', 'B',
			},
		},
	}
	for _, tc := range testcases {
		t.Run(tc.testname, func(t *testing.T) {
			got := tc.input.SerializePeerHandshake()

			if !bytes.Equal(got, tc.expected[:]) {
				t.Errorf("expected and got are different\nGOT:%x\nWANT:%x\n", got, tc.expected)
			}
		})
	}
}

// ==============================================================
//                    Deserializing Tests
// ==============================================================

func TestDeserialize(t *testing.T) {
	type TestCase struct {
		testname    string
		input       [68]byte
		expected    *PeerHandshake
		expectedErr error
	}

	testcases := []TestCase{
		{
			testname:    "invalid protocol name length",
			input:       [68]byte{},
			expected:    nil,
			expectedErr: ErrInvalidHandshakeLengthMsg,
		},

		{
			testname:    "invalid protocol name",
			input:       [68]byte{19}, // valid length byte, but an empty protocol name
			expected:    nil,
			expectedErr: ErrInvalidProtocolNameMsg,
		},

		{
			testname: "valid handshake minimal",
			input: [68]byte{
				19,
				'B', 'i', 't', 'T', 'o', 'r', 'r', 'e', 'n', 't', ' ',
				'p', 'r', 'o', 't', 'o', 'c', 'o', 'l',
			},
			expected: &PeerHandshake{
				StrLen:       19,
				ProtocolName: "BitTorrent protocol",
			},
			expectedErr: nil,
		},

		{
			testname: "infohash present",
			input: [68]byte{
				19,
				'B', 'i', 't', 'T', 'o', 'r', 'r', 'e', 'n', 't', ' ',
				'p', 'r', 'o', 't', 'o', 'c', 'o', 'l',
				0, 0, 0, 0, 0, 0, 0, 0,
				1, 2, 3, 4, 5, 6, 7, 8, 9, 10,
				11, 12, 13, 14, 15, 16, 17, 18, 19, 20,
			},
			expected: &PeerHandshake{
				StrLen:       19,
				ProtocolName: "BitTorrent protocol",
				InfoHash: [20]byte{
					1, 2, 3, 4, 5, 6, 7, 8, 9, 10,
					11, 12, 13, 14, 15, 16, 17, 18, 19, 20,
				},
			},
			expectedErr: nil,
		},

		{
			testname: "peer id present",
			input: [68]byte{
				19,
				'B', 'i', 't', 'T', 'o', 'r', 'r', 'e', 'n', 't', ' ',
				'p', 'r', 'o', 't', 'o', 'c', 'o', 'l',
				0, 0, 0, 0, 0, 0, 0, 0,
				0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
				0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
				'-', 'G', 'O', '0', '0', '0', '1', '-',
				'1', '2', '3', '4', '5', '6', '7', '8',
				'9', '0', 'A', 'B',
			},
			expected: &PeerHandshake{
				StrLen:       19,
				ProtocolName: "BitTorrent protocol",
				PeerID: [20]byte{
					'-', 'G', 'O', '0', '0', '0', '1', '-',
					'1', '2', '3', '4', '5', '6', '7', '8',
					'9', '0', 'A', 'B',
				},
			},
			expectedErr: nil,
		},
	}

	for _, tc := range testcases {
		t.Run(tc.testname, func(t *testing.T) {
			got, err := DeserializePeerHandshake(tc.input)

			if !errors.Is(err, tc.expectedErr) {
				t.Fatalf("expected error %v, got: %v", tc.expectedErr, err)
			}

			if !reflect.DeepEqual(got, tc.expected) {
				t.Errorf("Got and want were different\nGOT:\n%+v\nWANT:\n%+v", got, tc.expected)
			}

		})
	}

}

// ==============================================================
//                 Deserializing Tests (Message)
// ==============================================================

func TestMessageDeserializingMessage(T *testing.T) {
	type TestCase struct {
		testname    string
		input       Message
		pieceCount  uint32
		expected    []byte
		expectedErr error
	}

	testcases := []TestCase{
		{
			testname: "choke message has no payload",
			input: Message{
				ID:      MsgChoke,
				Payload: nil,
			},
			expected: []byte{0, 0, 0, 1, 0},
		},
		{
			testname: "choke message has empty payload",
			input: Message{
				ID:      MsgChoke,
				Payload: []byte{},
			},
			expected: []byte{0, 0, 0, 1, 0},
		},
		{
			testname: "unchoke message has no payload",
			input:    Message{ID: MsgUnchoke},
			expected: []byte{0, 0, 0, 1, 1},
		},
		{
			testname: "interested message has no payload",
			input:    Message{ID: MsgInterested},
			expected: []byte{0, 0, 0, 1, 2},
		},
		{
			testname: "not interested message has no payload",
			input:    Message{ID: MsgNotInterested},
			expected: []byte{0, 0, 0, 1, 3},
		},
		{
			testname: "choke message rejects payload",
			input: Message{
				ID:      MsgChoke,
				Payload: []byte{0},
			},
			expectedErr: ErrMessageContainsPaylod,
		},
		{
			testname: "unchoke message rejects payload",
			input: Message{
				ID:      MsgUnchoke,
				Payload: []byte{0},
			},
			expectedErr: ErrMessageContainsPaylod,
		},
		{
			testname: "interested message rejects payload",
			input: Message{
				ID:      MsgInterested,
				Payload: []byte{0},
			},
			expectedErr: ErrMessageContainsPaylod,
		},
		{
			testname: "not interested message rejects payload",
			input: Message{
				ID:      MsgNotInterested,
				Payload: []byte{0},
			},
			expectedErr: ErrMessageContainsPaylod,
		},
		{
			testname: "have message for piece 1234",
			input: Message{
				ID:      MsgHave,
				Payload: utils.DecodeHexstrOrPanic("000004D2"),
			},
			expected: []byte{0, 0, 0, 5, 4, 0, 0, 4, 210},
		},
		{
			testname: "have message for piece zero",
			input: Message{
				ID:      MsgHave,
				Payload: []byte{0, 0, 0, 0},
			},
			expected: []byte{0, 0, 0, 5, 4, 0, 0, 0, 0},
		},
		{
			testname:   "bitfield preserves zero and set bits",
			pieceCount: 16,
			input: Message{
				ID:      MsgBitfield,
				Payload: []byte{0x00, 0xff},
			},
			expected: []byte{0, 0, 0, 3, 5, 0x00, 0xff},
		},
		{
			testname: "request message with nonzero offset",
			input: Message{
				ID:      MsgRequest,
				Payload: utils.DecodeHexstrOrPanic("000004D20000400000004000"),
			},
			expected: []byte{
				0, 0, 0, 13, 6,
				0, 0, 4, 210, // piece 1234
				0, 0, 64, 0, // offset 16384
				0, 0, 64, 0, // block length 16384
			},
		},
		{
			testname: "piece message preserves binary block data",
			input: Message{
				ID:      MsgPiece,
				Payload: utils.DecodeHexstrOrPanic("000004D20000400000FF80"),
			},
			expected: []byte{
				0, 0, 0, 12, 7,
				0, 0, 4, 210, // piece 1234
				0, 0, 64, 0, // offset 16384
				0x00, 0xff, 0x80, // block data
			},
		},
		{
			testname: "cancel message matches requested block",
			input: Message{
				ID:      MsgCancel,
				Payload: utils.DecodeHexstrOrPanic("000004D20000400000004000"),
			},
			expected: []byte{
				0, 0, 0, 13, 8,
				0, 0, 4, 210, // piece 1234
				0, 0, 64, 0, // offset 16384
				0, 0, 64, 0, // block length 16384
			},
		},
		{
			testname:   "length 255 fits in one byte",
			pieceCount: 2032,
			input: Message{
				ID:      MsgBitfield,
				Payload: bytes.Repeat([]byte{0xa5}, 254),
			},
			expected: append([]byte{0, 0, 0, 255, 5}, bytes.Repeat([]byte{0xa5}, 254)...),
		},
		{
			testname:   "length 256 uses big endian carry",
			pieceCount: 2040,
			input: Message{
				ID:      MsgBitfield,
				Payload: bytes.Repeat([]byte{0xa5}, 255),
			},
			expected: append([]byte{0, 0, 1, 0, 5}, bytes.Repeat([]byte{0xa5}, 255)...),
		},
		{
			testname:   "length 257 uses both low bytes",
			pieceCount: 2048,
			input: Message{
				ID:      MsgBitfield,
				Payload: bytes.Repeat([]byte{0xa5}, 256),
			},
			expected: append([]byte{0, 0, 1, 1, 5}, bytes.Repeat([]byte{0xa5}, 256)...),
		},
	}

	for _, tc := range testcases {
		T.Run(tc.testname, func(t *testing.T) {
			got, err := tc.input.Deserialize(tc.pieceCount)

			if !errors.Is(err, tc.expectedErr) {
				t.Fatalf("expected error %v, got: %v", tc.expectedErr, err)
			}

			if !bytes.Equal(got, tc.expected) {
				t.Errorf("got:  % x\nwant: % x", got, tc.expected)
			}
		})
	}

}

func TestMessagePayloadValidation(t *testing.T) {
	testcases := []struct {
		name        string
		id          messageID
		payload     []byte
		pieceCount  uint32
		expectedErr error
	}{
		{name: "choke with payload", id: MsgChoke, payload: []byte{0}, expectedErr: ErrMessageContainsPaylod},
		{name: "unchoke with payload", id: MsgUnchoke, payload: []byte{0}, expectedErr: ErrMessageContainsPaylod},
		{name: "interested with payload", id: MsgInterested, payload: []byte{0}, expectedErr: ErrMessageContainsPaylod},
		{name: "not interested with payload", id: MsgNotInterested, payload: []byte{0}, expectedErr: ErrMessageContainsPaylod},
		{name: "have without payload", id: MsgHave, expectedErr: ErrHaveMessageDoesNotHaveLengthFourPayload},
		{name: "have short payload", id: MsgHave, payload: make([]byte, 3), expectedErr: ErrHaveMessageDoesNotHaveLengthFourPayload},
		{name: "have exact payload", id: MsgHave, payload: make([]byte, 4)},
		{name: "have long payload", id: MsgHave, payload: make([]byte, 5), expectedErr: ErrHaveMessageDoesNotHaveLengthFourPayload},
		{name: "request without payload", id: MsgRequest, expectedErr: ErrRequestMessageInvalidPayloadLength},
		{name: "request short payload", id: MsgRequest, payload: make([]byte, 11), expectedErr: ErrRequestMessageInvalidPayloadLength},
		{name: "request exact payload", id: MsgRequest, payload: utils.DecodeHexstrOrPanic("000000000000000000004000")},
		{name: "request long payload", id: MsgRequest, payload: make([]byte, 13), expectedErr: ErrRequestMessageInvalidPayloadLength},
		{name: "cancel without payload", id: MsgCancel, expectedErr: ErrCancelMessageInvalidPayloadLength},
		{name: "cancel short payload", id: MsgCancel, payload: make([]byte, 11), expectedErr: ErrCancelMessageInvalidPayloadLength},
		{name: "cancel exact payload", id: MsgCancel, payload: utils.DecodeHexstrOrPanic("000000000000000000004000")},
		{name: "cancel long payload", id: MsgCancel, payload: make([]byte, 13), expectedErr: ErrCancelMessageInvalidPayloadLength},
		{name: "piece without payload", id: MsgPiece, expectedErr: ErrPieceMessagePayloadTooSmall},
		{name: "piece missing offset byte", id: MsgPiece, payload: make([]byte, 7), expectedErr: ErrPieceMessagePayloadTooSmall},
		{name: "piece without block data", id: MsgPiece, payload: make([]byte, 8), expectedErr: ErrPieceMessagePayloadTooSmall},
		{name: "piece with one byte of data", id: MsgPiece, payload: make([]byte, 9)},
		{name: "piece with 16 KiB block", id: MsgPiece, payload: make([]byte, 8+16*1024)},
		{name: "bitfield for zero pieces", id: MsgBitfield},
		{name: "bitfield missing payload", id: MsgBitfield, pieceCount: 1, expectedErr: ErrBitfieldMessageInvalidPayloadLength},
		{name: "bitfield for one piece", id: MsgBitfield, pieceCount: 1, payload: []byte{0x80}},
		{name: "bitfield for eight pieces", id: MsgBitfield, pieceCount: 8, payload: []byte{0xff}},
		{name: "bitfield for nine pieces rounds up", id: MsgBitfield, pieceCount: 9, payload: []byte{0xff, 0x80}},
		{name: "bitfield short payload", id: MsgBitfield, pieceCount: 9, payload: []byte{0xff}, expectedErr: ErrBitfieldMessageInvalidPayloadLength},
		{name: "bitfield long payload", id: MsgBitfield, pieceCount: 9, payload: []byte{0xff, 0x80, 0}, expectedErr: ErrBitfieldMessageInvalidPayloadLength},
		{name: "bitfield piece count cannot wrap", id: MsgBitfield, pieceCount: ^uint32(0), expectedErr: ErrBitfieldMessageInvalidPayloadLength},
		{name: "ID above supported range", id: messageID(9), expectedErr: ErrMessageIDIsNotValid},
		{name: "maximum byte ID", id: messageID(255), expectedErr: ErrMessageIDIsNotValid},
	}

	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			message := Message{ID: tc.id, Payload: tc.payload}

			t.Run("outgoing", func(t *testing.T) {
				encoded, err := message.Deserialize(tc.pieceCount)
				if !errors.Is(err, tc.expectedErr) {
					t.Fatalf("expected error %v, got: %v", tc.expectedErr, err)
				}
				if err != nil && encoded != nil {
					t.Fatalf("expected no encoded bytes on error, got: % x", encoded)
				}
			})

			t.Run("incoming", func(t *testing.T) {
				// Build a correctly framed packet independently of the encoder so
				// invalid payloads can exercise the decoder's validation too.
				packet := make([]byte, 5+len(tc.payload))
				binary.BigEndian.PutUint32(packet[:4], uint32(1+len(tc.payload)))
				packet[4] = byte(tc.id)
				copy(packet[5:], tc.payload)

				decoded, err := SerializePeerMessage(packet, tc.pieceCount)
				if !errors.Is(err, tc.expectedErr) {
					t.Fatalf("expected error %v, got: %v", tc.expectedErr, err)
				}
				if err != nil {
					return
				}
				if decoded.ID != message.ID || !bytes.Equal(decoded.Payload, message.Payload) {
					t.Fatalf("got %+v, want %+v", decoded, message)
				}
			})
		})
	}
}

func TestSerializePeerMessage(T *testing.T) {
	type TestCase struct {
		testname    string
		input       []byte
		pieceCount  uint32
		expected    Message
		expectedErr error
	}

	testcases := []TestCase{
		{
			testname: "serialize choke message",
			input:    []byte{0, 0, 0, 1, 0},
			expected: Message{
				ID: MsgChoke,
			},
		},
		{
			// length of message is advertised as 1 (just the ID) but 2 bytes were given (1 for ID and 1 for payload)
			testname:    "wrong advertised length",
			input:       []byte{0, 0, 0, 1, 0, 0},
			expectedErr: ErrMessageLenIsNotAsAdvertised,
		},
		{
			testname: "serialize unchoke message",
			input:    []byte{0, 0, 0, 1, 1},
			expected: Message{
				ID: MsgUnchoke,
			},
		},
		{
			testname: "serialize interested message",
			input:    []byte{0, 0, 0, 1, 2},
			expected: Message{
				ID: MsgInterested,
			},
		},
		{
			testname: "serialize not interested message",
			input:    []byte{0, 0, 0, 1, 3},
			expected: Message{
				ID: MsgNotInterested,
			},
		},
		{
			testname:   "serialize bitfield message",
			input:      []byte{0, 0, 0, 3, 5, 0, 255},
			pieceCount: 16,
			expected: Message{
				ID:      MsgBitfield,
				Payload: []byte{0, 255},
			},
		},
		{
			testname: "serialize have message",
			input:    []byte{0, 0, 0, 5, 4, 0, 0, 4, 210},
			expected: Message{ID: MsgHave, Payload: []byte{0, 0, 4, 210}},
		},
		{
			testname: "serialize request message",
			input:    utils.DecodeHexstrOrPanic("0000000D06000004D20000400000004000"),
			expected: Message{ID: MsgRequest, Payload: utils.DecodeHexstrOrPanic("000004D20000400000004000")},
		},
		{
			testname: "serialize piece message",
			input:    utils.DecodeHexstrOrPanic("0000000C07000004D20000400000FF80"),
			expected: Message{ID: MsgPiece, Payload: utils.DecodeHexstrOrPanic("000004D20000400000FF80")},
		},
		{
			testname: "serialize cancel message",
			input:    utils.DecodeHexstrOrPanic("0000000D08000004D20000400000004000"),
			expected: Message{ID: MsgCancel, Payload: utils.DecodeHexstrOrPanic("000004D20000400000004000")},
		},
		{
			testname:    "empty message",
			expectedErr: ErrPeerMessageIsTooSmall,
		},
		{
			testname:    "truncated header",
			input:       []byte{0, 0, 0},
			expectedErr: ErrPeerMessageIsTooSmall,
		},
		{
			testname:    "missing message ID",
			input:       []byte{0, 0, 0, 1},
			expectedErr: ErrPeerMessageIsTooSmall,
		},
		{
			testname:    "advertised length exceeds message",
			input:       []byte{0, 0, 0, 2, 0},
			expectedErr: ErrMessageLenIsNotAsAdvertised,
		},
		{
			testname:    "maximum advertised length cannot wrap",
			input:       []byte{255, 255, 255, 255, 0},
			expectedErr: ErrMessageLenIsNotAsAdvertised,
		},
	}

	for _, tc := range testcases {
		T.Run(tc.testname, func(t *testing.T) {
			got, gotErr := SerializePeerMessage(tc.input, tc.pieceCount)

			if !errors.Is(gotErr, tc.expectedErr) {
				t.Fatalf("expected error %v, got: %v", tc.expectedErr, gotErr)
			}

			if !bytes.Equal(got.Payload, tc.expected.Payload) || got.ID != tc.expected.ID {
				t.Fatalf("got output and want output were not the same\nGOT:\n%+v\nWANT:\n%+v\n", got, tc.expected)
			}
		})
	}

}

// TODO: implement
func TestDeserializePeerMessage(T *testing.T) {
	type TestCase struct {
		testname    string
		input       []byte
		pieceCount  uint32
		expected    Message
		expectedErr error
	}

	testcases := []TestCase{}

	for _, tc := range testcases {
		T.Run(tc.testname, func(t *testing.T) {

		})
	}
}
