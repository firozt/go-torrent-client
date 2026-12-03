package utils

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/url"
	"os"
	"time"
)

type TrackerList struct {
	UDP         []string `json:"udp"`
	HTTP        []string `json:"http"`
	LastTimeRan time.Time      `json:"last"` //idk yet
}

func GetTorrentList() (*TrackerList, error) {
	const PATH_TO_LIST = "./../../../trackers.json"

	trackerListFile, err := os.Open(PATH_TO_LIST)

	if err != nil {
		return nil, err
	}

	defer trackerListFile.Close()

	info, _ := trackerListFile.Stat()
	data, err := io.ReadAll(trackerListFile)

	if err != nil {
		return nil, err
	}

	lastTimeRan := info.ModTime()

	var trackedList TrackerList
	json.Unmarshal(data, &trackedList)

	trackedList.LastTimeRan = lastTimeRan
	return &trackedList, err

}

// takes in somethin like
// dd8255ecdc7ca55fb0bbf81323d87062db1f6d1c
// panics if error occurs
func HexStrToInfoHash(hexstr string) [20]byte {
	val, err := hex.DecodeString(hexstr)

	if err != nil {
		panic(err)
	}

	var res [20]byte

	copy(res[:], val)


	return res

}

// usefull for test fixtures
func DecodeHexstrOrPanic(hexstr string) []byte {
	val, err := hex.DecodeString(hexstr)
	if err != nil {
		panic(err)
	}

	return val
}



// SendAndRecvUDP is a generic function that sends a message to
// a url over udp and waits 5s for a response and returns it
// uses OS given free port and uses hosts network IPv4
func SendAndRecvUDP(udpURL *url.URL, msg []byte) ([]byte, error) {
	// get address
	raddr, err := net.ResolveUDPAddr("udp", udpURL.Host)
	if err != nil {
		return nil, err
	}

	// start up a socket to send the mesage
	conn, err := net.DialUDP("udp", nil, raddr)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	// listen on the socket for a response
	_, err = conn.Write(msg)
	if err != nil {
		return nil, err
	}

	// add a timeout of 5s
	err = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if err != nil {
		return nil, err
	}

	// read response
	buf := make([]byte, 2048)
	n, err := conn.Read(buf)
	if err != nil {
		return nil, err
	}

	return buf[:n], nil
}


func RandomUint32() uint32 {
	var b [4]byte
	rand.Read(b[:])
	return binary.BigEndian.Uint32(b[:])
}

func Random20Bytes() [20]byte {
	var b [20]byte
	_, err := rand.Read(b[:])
	if err != nil {
		panic("random 20 bytes panic")
	}
	return b
}

