package course

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
	"testing"
)

func TestSM3Vectors(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"abc", "66c7f0f462eeedd9d1f2d46bdc10e4e24167c4875cf2f7a2297da02b8f4ba8e0"},
		{"", "1ab21d8355cfa17f8e61194831e81a8f22bec8c728fefb747ed035eb5082aa2b"},
		{strings.Repeat("abcd", 16), "debe9ff92275b8a138604889c18e5a4d6fdb70e5387e5765293dcba39c0c5732"},
	} {
		got := sm3Sum([]byte(tc.in))
		if hex.EncodeToString(got[:]) != tc.want {
			t.Fatalf("SM3(%q) = %x, want %s", tc.in, got, tc.want)
		}
	}
}

func TestSM2EncryptDecryptRoundTrip(t *testing.T) {
	limit := new(big.Int).Sub(sm2N, big.NewInt(1))
	priv, err := rand.Int(rand.Reader, limit)
	if err != nil {
		t.Fatal(err)
	}
	priv.Add(priv, big.NewInt(1))
	pub := sm2ScalarMult(sm2G, priv)
	if pub.inf || !sm2OnCurve(pub) {
		t.Fatal("invalid generated public key")
	}
	pubHex := "04" + hex.EncodeToString(leftPad32(pub.x)) + hex.EncodeToString(leftPad32(pub.y))
	parsed, err := sm2ParsePublic(pubHex)
	if err != nil {
		t.Fatal(err)
	}
	privHex := fmt.Sprintf("%064x", priv)
	for _, msg := range [][]byte{
		[]byte("hello yhxt"),
		[]byte("中文 payload {\"teachId\":\"B3309\"}"),
		bytes.Repeat([]byte("A"), 200),
	} {
		ct, err := sm2EncryptPoint(parsed, msg)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(ct, "04") || len(ct) != (65+32+len(msg))*2 {
			t.Fatalf("unexpected ciphertext format: len=%d prefix=%q", len(ct), ct[:2])
		}
		pt, err := sm2Decrypt(privHex, ct)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(pt, msg) {
			t.Fatalf("roundtrip mismatch: %q != %q", pt, msg)
		}
		if _, err := sm2Decrypt(privHex, ct[:len(ct)-2]+"00"); err == nil {
			t.Fatal("tampered ciphertext accepted")
		}
	}
}

func TestYhxtEncryptDO(t *testing.T) {
	j1, err := yhxtEncryptDO(map[string]any{"teachId": "B3309", "termId": "126"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(j1, "04") || len(j1) < 200 || len(j1)%2 != 0 {
		t.Fatalf("unexpected _j length/prefix: %d %q", len(j1), j1[:2])
	}
	if _, err := hex.DecodeString(j1); err != nil {
		t.Fatal("non-hex _j")
	}
	j2, err := yhxtEncryptDO(map[string]any{"teachId": "B3309", "termId": "126"})
	if err != nil {
		t.Fatal(err)
	}
	if j1 == j2 {
		t.Fatal("SM2 encryption should be randomized")
	}
}

func TestDirectPayload(t *testing.T) {
	path, payload, err := directPayload("GET", "/register/student-course-list/course-capacity?teachIds=B3309", nil)
	if err != nil || path != "/register/student-course-list/course-capacity" || payload["teachIds"] != "B3309" || len(payload) != 1 {
		t.Fatal(path, payload, err)
	}
	path, payload, err = directPayload("GET", "/register/student-course-list/my-courses", nil)
	if err != nil || path != "/register/student-course-list/my-courses" || len(payload) != 0 {
		t.Fatal(path, payload, err)
	}
	path, payload, err = directPayload("POST", selectPath, map[string]any{"teachId": "B", "termId": "126", "ignoreTimeConflict": false})
	if err != nil || path != selectPath || payload["teachId"] != "B" || payload["ignoreTimeConflict"] != false {
		t.Fatal(path, payload, err)
	}
	path, payload, err = directPayload("DELETE", base+"-list/B", map[string]any{"courseSelectionClient": "web"})
	if err != nil || path != base+"-list/B" || payload["courseSelectionClient"] != "web" {
		t.Fatal(path, payload, err)
	}
}
