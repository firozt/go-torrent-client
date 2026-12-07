package torrentclient
// this test file only contains live test and should
// be treated as E2E test environment tests
// these files should be skipped on CI/CD, using the filter command
//
//  `go test -v -skip '(?i)live' ./... | nvim - `


import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"
	"time"

	peers "github.com/firozt/go-torrent/src/internal/Peers"
	torrent "github.com/firozt/go-torrent/src/internal/Torrent"
	tracker "github.com/firozt/go-torrent/src/internal/Tracker"
	utils "github.com/firozt/go-torrent/src/internal/Utils"
)

func TestHandleHTTPSchemeLive(t *testing.T) {
	type TestCase struct {
		testname    string
		input       string // tobe converted to url obj
		expected    *tracker.TrackerResponse
		throwsError bool
	}

	testcase := []TestCase{
		{
			testname: "sanity check",
			input:    "https://torrent.ubuntu.com/announce",
			expected: &tracker.TrackerResponse{
				FailureReason: "Requested download is not authorized for use with this tracker.",
			},
			throwsError: false,
		},
		{
			testname:    "invalid scheme",
			input:       "udp://tracker.dmcomic.org:2710/announce",
			expected:    nil,
			throwsError: true,
		},
	}
	TF := &torrent.TorrentFile{
		Name:         "ubuntu-24.04.iso",
		Announce:     []string{"https://torrent.ubuntu.com/announce"},
		InfoHash:     [20]byte{'T', 'E', 'S', 'T', 'I', 'N', 'G', 'H', 'A', 'S', 'H'},
		CreationDate: 1700000000,
		PieceLength:  256 * 1024,
		Pieces: [][20]byte{
			{'P', 'I', 'E', 'C', 'E', '0', '0', '1'},
			{'P', 'I', 'E', 'C', 'E', '0', '0', '2'},
		},
		Length: 1024 * 1024 * 1024,
		Files: []torrent.TorrentFileField{
			{
				Path:   []string{"ubuntu-24.04.iso"},
				Length: 1024 * 1024 * 1024,
			},
		},
	}
	for _, tc := range testcase[:] {
		t.Run(tc.testname, func(t *testing.T) {
			client := NewTorrentClient(1234)

			u, _ := url.Parse(tc.input)
			got, err := client.httpHandshakeProtocol(u, TF)

			// err expected and none given
			if tc.throwsError && err == nil {
				t.Errorf("An error was expected however none were thrown")
				return
			}

			// err thrown none expected
			if !tc.throwsError && err != nil {
				t.Errorf("An error was thrown none expected, %v", err)
				return
			}

			// valid err
			if err != nil {
				return
			}

			// compare only fields we can know before making the request
			if tc.expected.FailureReason != got.FailureReason {
				t.Errorf("Got and want are not equal\nGOT:\n%+v\nWANT:\n%+v\n", *got, *tc.expected)
			}

			// if !reflect.DeepEqual(got, tc.expected) {
			// 	t.Errorf("Got and want are not equal\nGOT:\n%+v\nWANT:\n%+v\n", *got, *tc.expected)
			// }
		})
	}
}

func TestHTTPURLSchemeSlowServerLive(t *testing.T) {

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := TorrentClient{}
	t.Run("Slow server check", func(t *testing.T) {
		u, err := url.Parse(server.URL)

		if err != nil {
			t.Errorf("DEV ERR: cannot make server - %s", err)
		}
		_, serverErr := client.httpHandshakeProtocol(u, &torrent.TorrentFile{})

		if serverErr == nil {
			t.Errorf("Expected an error did not recieve any")
		}
	})

}

// commented out since it may mess up other tests by making too many connect requests to trackers
// func TestSendConnectUDPReq(t *testing.T) {
// 	type TestCase struct {
// 		testname    string
// 		input       string // tobe converted to url obj
// 		expected    []byte
// 		throwsError bool
// 	}
//
// 	testcase := []TestCase{
// 		{
// 			testname:    "sanity check",
// 			input:       "udp://zer0day.ch:1337/announce",
// 			throwsError: false,
// 		},
// 	}
//
// 	for _, tc := range testcase {
// 		t.Run(tc.testname, func(t *testing.T) {
// 			u, _ := url.Parse(tc.input)
// 			client := TorrentClient{}
// 			got, gotErr := client.sendConnectUDPReq(u)
//
// 			if tc.throwsError && gotErr == nil {
// 				t.Errorf("Expected an error however recieved none")
// 			}
// 			if !tc.throwsError && gotErr != nil {
// 				t.Errorf("An error was thrown none expected, %v", gotErr)
// 			}
//
// 			if got == 0 {
// 				t.Errorf("Got and want are not equal\nGOT:\n%v\nWANT:\nNON-ZERO-NUM", got)
// 			}
// 		})
// 	}
// }
//

func TestUDPHandshakeLive(t *testing.T) {
	type Input struct {
		url         string
		torrentFile torrent.TorrentFile
	}
	type TestCase struct {
		testname  string
		input     Input
		expected  tracker.TrackerResponse
		throwsErr bool
	}

	testcases := []TestCase{
		{
			testname: "sanity check - failing",
			input: Input{
				url: "udp://tracker.opentrackr.org:1337/announce",
				torrentFile: torrent.TorrentFile{
				},
			},

			throwsErr: false,
			expected: tracker.TrackerResponse{
				FailureReason: "Your client forgot to send your torrent's info_hash. Please upgrade your client.",
			},
		},
		{ // sanity check passing
			testname: "big-buck-bunny info hash",
			input: Input{
				url: "udp://tracker.opentrackr.org:1337/announce", //big-buck-bunny.torrent
				torrentFile: torrent.TorrentFile{
					InfoHash: utils.HexStrToInfoHash("dd8255ecdc7ca55fb0bbf81323d87062db1f6d1c"),
				},
			},

			throwsErr: false,
			expected: tracker.TrackerResponse{
				FailureReason: "",
				Interval:      0,
				TrackerID:     "",
				Complete:      0,
				Incomplete:    0,
				RawPeers:      nil,
			},
		},
	}

	for _, tc := range testcases[1:] {
		t.Run(tc.testname, func(t *testing.T) {
			client := NewTorrentClient(1234)
			got, err := client.getTrackerResponse(tc.input.url, &tc.input.torrentFile)
			if err != nil {
				t.Errorf("got unexptected error, %+v", err)
			}
			fmt.Printf("[TEST]: got -> %+v\n", got)
			if got == nil {
				t.Error("tracker response is nil")
			}
			peers, errp := got.GetPeers()
			if errp != nil {
				t.Errorf("peers err, %+v", errp)
			}
			fmt.Printf("[TEST]: %+v", peers)
			if tc.throwsErr && err == nil {
				t.Errorf("Expected an error however recieved none")
			}
			if !tc.throwsErr && err != nil {
				t.Errorf("An error was thrown none expected, %v", err)
			}
			if reflect.DeepEqual(got, &tc.expected) {
				t.Errorf("got and expected are not equal\nGOT:\n%v,WANTED:\n%v", got, tc.expected)
			}

		})
	}
}

func TestTorrentLive(t *testing.T) {

	tclient := NewTorrentClient(12345)
	t.Run("sanity check", func(t *testing.T) {
		torrentfile := torrent.TorrentFile{
			Name: "Big Buck Bunny",
			Announce: []string{
				"udp://tracker.leechers-paradise.org:6969",
				"udp://tracker.coppersurfer.tk:6969",
				"udp://tracker.opentrackr.org:1337",
				"udp://explodie.org:6969",
				"udp://tracker.empire-js.us:1337",
				"wss://tracker.btorrent.xyz",
				"wss://tracker.openwebtorrent.com",
				"wss://tracker.fastcast.nz",
			},
			InfoHash: [20]byte{
				0xdd, 0x82, 0x55, 0xec, 0xdc,
				0x7c, 0xa5, 0x5f, 0xb0, 0xbb,
				0xf8, 0x13, 0x23, 0xd8, 0x70,
				0x62, 0xdb, 0x1f, 0x6d, 0x1c,
			},
			CreationDate: 1490916601,
			PieceLength:  262144,
			// Pieces:       pieces,
			Length: 276445467,
			Files:  nil,
		}

		tclient.StartTorrent(torrentfile)

		// if tc.throwsErr && err == nil {
		// 	t.Errorf("Expected an error however recieved none")
		// }
		//
		// if !tc.throwsErr && err != nil {
		// 	t.Errorf("An error was thrown none expected, %v", err)
		// }
		//
		// if got == nil {
		// 	t.Errorf("got was nill, expected a non nil tcp connection object")
		// }

	})
}

func TestPeerHandshakeLive(t *testing.T) {
	type TestInput struct {
		peer     peers.Peer
		infoHash [20]byte
	}

	type TestCase struct {
		testname  string
		input     TestInput
		throwsErr bool
	}

	// TODO: find a way to test this effectively
	// testcases := []TestCase{
		// {
		// testname: "sanity check",
		// input: TestInput{
		// 	peer:     peers.Peer{},
		// 	infoHash: [20]byte{},
		// },
		// },
	// }

	// for _, tc := range testcases {
	// 	t.Run(tc.testname, func(t *testing.T) {
	// 		_, err := tc.input.peer.PeerHandshakeProtocol(tc.input.infoHash, [20]byte{})
	//
	// 		if tc.throwsErr && err == nil {
	// 			t.Errorf("Expected an error however recieved none")
	// 		}
	//
	// 		if !tc.throwsErr && err != nil {
	// 			t.Errorf("An error was thrown none expected, %v", err)
	// 		}
	//
	// 		// if got == peers.PeerConn{} {
	// 		// 	t.Errorf("got was nill, expected a non nil tcp connection object")
	// 		// }
	//
	// 	})
	// }
}

/*
http://tracker.dmcomic.org:2710/announce

curl -G http://tracker.dmcomic.org:2710/announce\
  --data-urlencode "info_hash=\x12\x34\x56\x78\x90\xab\xcd\xef\x12\x34\x56\x78\x90\xab\xcd\xef\x12\x34\x56\x78" \
  --data-urlencode "peer_id=-GO0001-123456789012" \
  --data "port=6881" \
  --data "uploaded=0" \
  --data "downloaded=0" \
  --data "left=123456789" \
  --data "compact=1" \
  --data "event=started"

*/
