package peers

import (
	"fmt"
	"net"
)

// this file defines all errors and error types specific for Peers
// note NOT all errors peer throws may be defined here, buw
// all errors defined here will be used in peers
//
// peers may throw generic IO/TCP/UDP errors etc or other shared errors

var (
	//  occurs when the compact peer list length is not a multiple of six bytes.
	ErrInvalidPeerBlob = fmt.Errorf("invalid Peer Blob")

	//  occurs when the peer has an empty IP address or a zero port.
	ErrMalformedPeerMsg = fmt.Errorf("peer is malformed")

	//  occurs when dialing the peer over TCP fails,
	ErrFailedToConnectToPeerMsg = fmt.Errorf("failed to connect to peer")

	// occurs when setting the connection's write deadline before sending the handshake fails.
	ErrFailedToSetHandshakeWriteDeadlineMsg = fmt.Errorf("failed to set handshake write deadline")

	//  occurs when writing the initial handshake fails, for example because the connection closes or the write deadline expires.
	ErrFailedToSendHandshakeMsg = fmt.Errorf("failed to send handshake")

	//  occurs when setting the connection's read deadline before receiving the peer's handshake fails.
	ErrFailedToSetHandshakeReadDeadlineMsg = fmt.Errorf("failed to set handshake read deadline")

	//  occurs when reading the full 68-byte reply fails, for example because the peer disconnects early or the read deadline expires.
	ErrFailedToReadPeerHandshakeMsg = fmt.Errorf("failed to read peer handshake")

	//  occurs when the received handshake fails validation of its protocol name length or protocol name.
	ErrFailedToDeserializePeerHandshakeMsg = fmt.Errorf("failed to deserialize peer handshake")

	//  occurs when the peer's handshake contains an info hash that differs from the requested torrent's info hash.
	ErrIncorrectInfoHashMsg = fmt.Errorf("peer returned incorrect infohash")

	//  occurs when the established connection is not a *net.TCPConn. This is a defensive check; dialing with the current "tcp" network returns that type.
	ErrExpectedTCPConnMsg = fmt.Errorf("expected *net.TCPConn")

	//  occurs when removing the read and write deadlines after a successful handshake fails.
	ErrFailedToClearConnectionDeadlinesMsg = fmt.Errorf("failed to clear connection deadlines")

	//  occurs when the handshake's protocol name length byte (StrLen) is not 19.
	ErrInvalidHandshakeLengthMsg = fmt.Errorf("field StrLen is not 19")

	//  occurs when the handshake's protocol name is not exactly "BitTorrent protocol".
	ErrInvalidProtocolNameMsg = fmt.Errorf("protocol name is not 'BitTorrent protocol'")

	// occurs when the binary blob could not be turned into a valid peer message
	ErrPeerMessageSerialization = fmt.Errorf("Could not serialize binary blob into a valid peer message")

	// peer is too small to be serialized
	ErrPeerMessageIsTooSmall = fmt.Errorf("the length of peer message is too small to be valid")

	// payload exists with a no payload ID
	ErrMessageContainsPaylod = fmt.Errorf("the peer message contains an ID that should not contain a payload, however a paylaod was given")

	// payload length is not the actual length
	ErrMessageLenIsNotAsAdvertised = fmt.Errorf("the length of the packet is not the same as the message legnth advertised")

	// Occurs when the message ID is outside the supported base protocol range 0-8.
	ErrMessageIDIsNotValid = fmt.Errorf("received message ID is not valid, does not fall between 0->8")

	ErrHaveMessageDoesNotHaveLengthFourPayload = fmt.Errorf("peer message does not have a payload length of four signifying piece index (max uint32)")

	// Occurs when a bitfield does not have one bit per torrent piece, rounded up to whole bytes.
	ErrBitfieldMessageInvalidPayloadLength = fmt.Errorf("bitfield payload length does not match the torrent piece count")

	// Occurs when a request does not contain a four-byte index, offset, and block length.
	ErrRequestMessageInvalidPayloadLength = fmt.Errorf("request payload length must be 12 bytes")

	// Occurs when a cancel does not contain a four-byte index, offset, and block length.
	ErrCancelMessageInvalidPayloadLength = fmt.Errorf("cancel payload length must be 12 bytes")

	// Occurs when a piece lacks its four-byte index, four-byte offset, or block data.
	ErrPieceMessagePayloadTooSmall = fmt.Errorf("piece payload length must be at least 9 bytes")

	// occurs when only some of the message was sent
	ErrShortWrite = fmt.Errorf("Error short write, only some of the bits in the message werer sent")
)

func ErrMalformedPeer(address string) error {
	return fmt.Errorf("%w - %s", ErrMalformedPeerMsg, address)
}

func ErrFailedToConnectToPeer(address string, err error) error {
	return fmt.Errorf("%w - %s: %w", ErrFailedToConnectToPeerMsg, address, err)
}

func ErrFailedToSetHandshakeWriteDeadline(err error) error {
	return fmt.Errorf("%w: %w", ErrFailedToSetHandshakeWriteDeadlineMsg, err)
}

func ErrFailedToSendHandshake(err error) error {
	return fmt.Errorf("%w: %w", ErrFailedToSendHandshakeMsg, err)
}

func ErrFailedToSetHandshakeReadDeadline(err error) error {
	return fmt.Errorf("%w: %w", ErrFailedToSetHandshakeReadDeadlineMsg, err)
}

func ErrFailedToReadPeerHandshake(err error) error {
	return fmt.Errorf("%w: %w", ErrFailedToReadPeerHandshakeMsg, err)
}

func ErrFailedToDeserializePeerHandshake(err error) error {
	return fmt.Errorf("%w: %w", ErrFailedToDeserializePeerHandshakeMsg, err)
}

func ErrIncorrectInfoHash(expected, got [20]byte) error {
	return fmt.Errorf("%w: expected %x, got %x", ErrIncorrectInfoHashMsg, expected, got)
}

func ErrExpectedTCPConn(conn net.Conn) error {
	return fmt.Errorf("%w, got %T", ErrExpectedTCPConnMsg, conn)
}

func ErrFailedToClearConnectionDeadlines(err error) error {
	return fmt.Errorf("%w: %w", ErrFailedToClearConnectionDeadlinesMsg, err)
}

func ErrInvalidHandshakeLength(length uint8) error {
	return fmt.Errorf("%w instead %d", ErrInvalidHandshakeLengthMsg, length)
}

func ErrInvalidProtocolName(name string) error {
	return fmt.Errorf("%w instead is %s", ErrInvalidProtocolNameMsg, name)
}
