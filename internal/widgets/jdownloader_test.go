package widgets

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var jdRecord = flag.Bool("jdrecord", false, "rewrite testdata/widgets/jdownloader/answers.json")

// The recording's request IDs are fixed, so its answers match.
func init() { jdRID = func() int64 { return 1 } }

// jdFixture is the recording's account and session (all invented).
const (
	jdEmail   = "user@example.invalid"
	jdSession = "0a1b2c3d4e5f60718293a4b5c6d7e8f9"
	jdDevice  = "f00dfeedcafe0123456789abcdef0123"
)

// TestJDownloaderRecording rewrites the encrypted recording with -jdrecord
// (the password is readFixture's "test-password").
func TestJDownloaderRecording(t *testing.T) {
	if !*jdRecord {
		t.Skip("-jdrecord rewrites the recording")
	}
	login := sha256.Sum256([]byte(jdEmail + "test-password" + "server"))
	device := sha256.Sum256([]byte(jdEmail + "test-password" + "device"))
	tok, _ := hex.DecodeString(jdSession)
	server := sha256.Sum256(append(login[:], tok...))
	dev := sha256.Sum256(append(device[:], tok...))
	enc := func(v any, key []byte) string {
		b, _ := json.Marshal(v)
		s, err := jdEncrypt(b, key)
		if err != nil {
			t.Fatal(err)
		}
		return "text:" + s
	}
	ans := map[string]string{
		"GET /my/connect":     enc(map[string]any{"sessiontoken": jdSession, "regaintoken": "00ff", "rid": 1}, login[:]),
		"GET /my/listdevices": enc(map[string]any{"list": []any{map[string]any{"name": "jd-01", "id": jdDevice, "type": "jd"}}, "rid": 1}, server[:]),
		"POST /t_" + jdSession + "_" + jdDevice + "/downloadsV2/queryPackages": enc(map[string]any{"rid": 1, "data": []any{
			map[string]any{"name": "Example Linux ISOs", "bytesLoaded": 350000000, "bytesTotal": 700000000, "speed": 2500000, "finished": false, "running": true, "status": "Downloading"},
			map[string]any{"name": "Demo Podcasts", "bytesLoaded": 120000000, "bytesTotal": 120000000, "speed": 0, "finished": true, "running": false, "status": "Finished"},
		}}, dev[:]),
	}
	b, _ := json.MarshalIndent(ans, "", "  ")
	if err := os.WriteFile(filepath.Join(fixtures, "jdownloader", "answers.json"), append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestJDownloaderCrypto: an answer encrypted with one key opens only with it.
func TestJDownloaderCrypto(t *testing.T) {
	k1 := sha256.Sum256([]byte("a"))
	k2 := sha256.Sum256([]byte("b"))
	s, err := jdEncrypt([]byte(`{"x":1}`), k1[:])
	if err != nil {
		t.Fatal(err)
	}
	if got, err := jdDecrypt(s, k1[:]); err != nil || string(got) != `{"x":1}` {
		t.Errorf("decrypt = %q, %v", got, err)
	}
	if got, err := jdDecrypt(s, k2[:]); err == nil && string(got) == `{"x":1}` {
		t.Error("the wrong key opened it")
	}
}
