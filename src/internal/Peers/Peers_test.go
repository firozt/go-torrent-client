// torrent client mock tests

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
	"fmt"
	"io"
	"net"
	"reflect"
	"strings"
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

func SetupPeerHandshake(T *testing.T, infohash [20]byte, clientId [20]byte) (net.Conn, chan error) {
	T.Helper()

	listener, peer := attatchClient(T)
	result := make(chan error, 1) // results from tested function goes here

	// attempt to connect to test client on another thread
	go func() {
		conn, err := peer.PeerHandshakeProtocol(infohash, clientId)
		if conn != nil {
			conn.Close()
		}
		result <- err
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

// ================== TESTS ================ //

func TestPeerHandshakeMocked_HappyPath(T *testing.T) {
	// setup state
	infohash := utils.HexStrToInfoHash("dd8255ecdc7ca55fb0bbf81323d87062db1f6d1c")
	clientID := utils.Random20Bytes()

	conn, result := SetupPeerHandshake(T, infohash, clientID)

	// test logic

	var request [68]byte
	if _, err := io.ReadFull(conn, request[:]); err != nil {
		T.Fatal(err)
	}
	if request[0] != 19 || string(request[1:20]) != "BitTorrent protocol" {
		T.Fatalf("unexpected handshake protocol: %q", request[:20])
	}
	if !bytes.Equal(request[28:48], infohash[:]) {
		T.Fatalf("unexpected info hash: %x", request[28:48])
	}
	if !bytes.Equal(request[48:68], clientID[:]) {
		T.Fatalf("unexpected client peer ID: %x", request[48:68])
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
	conn, result := SetupPeerHandshake(T, infohash, clientID)


	// test logic
	var request [68]byte
	if _, err := io.ReadFull(conn, request[:]); err != nil {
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
		if !strings.Contains(err.Error(), "incorrect infohash") {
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


func TestMakePeer(t *testing.T) {

	type TestCase struct {
		testname    string
		input       []byte
		expected    []Peer
		throwsError bool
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
			throwsError: false,
		},
		{
			testname: "valid single peer",
			input: []byte{
				0xAC, 0x10, 0x00, 0x02, 0x1F, 0x90, // 172.16.0.2:8080
			},
			expected: []Peer{
				{ipv4Addr: net.IP([]byte{0xAC, 0x10, 0x00, 0x02}), port: 8080},
			},
			throwsError: false,
		},
		{
			testname: "invalid incomplete peer",
			input: []byte{
				0x7F, 0x00, 0x00, 0x01, 0x1A, // only 5 bytes instead of 6
			},
			expected:    nil,
			throwsError: true,
		},
		{
			testname:    "valid empty blob",
			input:       []byte{},
			expected:    []Peer{},
			throwsError: false,
		},
		{
			testname: "invalid length not multiple of 6",
			input: []byte{
				0x7F, 0x00, 0x00, 0x01, 0x1A, 0xE1, // one full peer
				0xC0, 0xA8, 0x01, // only 3 bytes → incomplete second peer
			},
			expected:    nil,
			throwsError: true,
		},
	}

	for _, tc := range testcases {
		t.Run(tc.testname, func(t *testing.T) {
			got, gotErr := MakePeer(tc.input)

			if gotErr != nil && !tc.throwsError {
				t.Errorf("Got an unexpected error - %v", gotErr)
			}

			if gotErr == nil && tc.throwsError {
				t.Error("Error was expected, recieved none")
			}

			if !reflect.DeepEqual(got, tc.expected) {
				t.Errorf("Got and wanted are not equal\nGOT:%v\nWANTED:\n%v\n", got, tc.expected)
			}
		})
	}
}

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

func TestDeserialize(t *testing.T) {
	type TestCase struct {
		testname  string
		input     [68]byte
		expected  *PeerHandshake
		throwsErr bool
	}

	testcases := []TestCase{
		{
			testname:  "sanity check",
			input:     [68]byte{},
			expected:  &PeerHandshake{},
			throwsErr: true, // not a peer response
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
			throwsErr: false,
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
			throwsErr: false,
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
			throwsErr: false,
		},
	}

	for _, tc := range testcases {
		t.Run(tc.testname, func(t *testing.T) {
			got, err := DeserializePeerHandshake(tc.input)

			if tc.throwsErr && err == nil {
				t.Errorf("Expeceted an error got none")
				return
			}

			if !tc.throwsErr && err != nil {
				t.Errorf("Unexpected error - %s", err)
				return
			}

			if tc.throwsErr {
				return
			}

			if !reflect.DeepEqual(got, tc.expected) {
				t.Errorf("Got and want were different\nGOT:\n%+v\nWANT:\n%+v", got, tc.expected)
			}

		})
	}

}
