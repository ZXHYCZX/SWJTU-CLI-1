package course

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"sync"
	"time"
)

// yhxtSM2PublicKey is the SM2 public key embedded in the yhxt frontend bundle
// (module 602644). Requests carry SM2({_t: nowMs, _d: payload}) hex in "_j".
const yhxtSM2PublicKey = "049121366953ab694e775b71062461b91b1648316ae32d89ad1b59bc6a4b0a5c6184c9851df7e97b6a4948618c1e7a30d740dca436f0556cadce9bc4d67a179eab"

var (
	sm2P  = mustBigInt("FFFFFFFEFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF00000000FFFFFFFFFFFFFFFF")
	sm2A  = mustBigInt("FFFFFFFEFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF00000000FFFFFFFFFFFFFFFC")
	sm2B  = mustBigInt("28E9FA9E9D9F5E344D5A9E4BCF6509A7F39789F515AB8F92DDBCBD414D940E93")
	sm2N  = mustBigInt("FFFFFFFEFFFFFFFFFFFFFFFFFFFFFFFF7203DF6B21C6052B53BBF40939D54123")
	sm2Gx = mustBigInt("32C4AE2C1F1981195F9904466A39C9948FE30BBFF2660BE1715A4589334C74C7")
	sm2Gy = mustBigInt("BC3736A2F4F6779C59BDCEE36B692153D0A9877CC62A474002DF32E52139F0A0")
	sm2G  = sm2Point{x: sm2Gx, y: sm2Gy}
)

func mustBigInt(s string) *big.Int {
	v, ok := new(big.Int).SetString(s, 16)
	if !ok {
		panic("invalid hex constant")
	}
	return v
}

type sm2Point struct {
	x, y *big.Int
	inf  bool
}

func sm2OnCurve(p sm2Point) bool {
	if p.inf || p.x == nil || p.y == nil || p.x.Sign() < 0 || p.y.Sign() < 0 || p.x.Cmp(sm2P) >= 0 || p.y.Cmp(sm2P) >= 0 {
		return false
	}
	// y^2 == x^3 + ax + b (mod p)
	lhs := new(big.Int).Mul(p.y, p.y)
	lhs.Mod(lhs, sm2P)
	rhs := new(big.Int).Mul(p.x, p.x)
	rhs.Mul(rhs, p.x)
	rhs.Add(rhs, new(big.Int).Mul(sm2A, p.x))
	rhs.Add(rhs, sm2B)
	rhs.Mod(rhs, sm2P)
	return lhs.Cmp(rhs) == 0
}

func sm2PointDouble(p sm2Point) sm2Point {
	if p.inf || p.y.Sign() == 0 {
		return sm2Point{inf: true}
	}
	// lambda = (3*x^2 + a) / (2*y)
	num := new(big.Int).Mul(p.x, p.x)
	num.Mul(num, big.NewInt(3))
	num.Add(num, sm2A)
	num.Mod(num, sm2P)
	den := new(big.Int).Lsh(p.y, 1)
	den.Mod(den, sm2P)
	inv := new(big.Int).ModInverse(den, sm2P)
	if inv == nil {
		return sm2Point{inf: true}
	}
	lam := new(big.Int).Mul(num, inv)
	lam.Mod(lam, sm2P)
	x3 := new(big.Int).Mul(lam, lam)
	x3.Sub(x3, new(big.Int).Lsh(p.x, 1))
	x3.Mod(x3, sm2P)
	y3 := new(big.Int).Sub(p.x, x3)
	y3.Mul(y3, lam)
	y3.Sub(y3, p.y)
	y3.Mod(y3, sm2P)
	return sm2Point{x: x3, y: y3}
}

func sm2PointAdd(p, q sm2Point) sm2Point {
	if p.inf {
		return q
	}
	if q.inf {
		return p
	}
	if p.x.Cmp(q.x) == 0 {
		if p.y.Cmp(q.y) != 0 || p.y.Sign() == 0 {
			return sm2Point{inf: true}
		}
		return sm2PointDouble(p)
	}
	// lambda = (yq - yp) / (xq - xp)
	num := new(big.Int).Sub(q.y, p.y)
	num.Mod(num, sm2P)
	den := new(big.Int).Sub(q.x, p.x)
	den.Mod(den, sm2P)
	inv := new(big.Int).ModInverse(den, sm2P)
	if inv == nil {
		return sm2Point{inf: true}
	}
	lam := new(big.Int).Mul(num, inv)
	lam.Mod(lam, sm2P)
	x3 := new(big.Int).Mul(lam, lam)
	x3.Sub(x3, p.x)
	x3.Sub(x3, q.x)
	x3.Mod(x3, sm2P)
	y3 := new(big.Int).Sub(p.x, x3)
	y3.Mul(y3, lam)
	y3.Sub(y3, p.y)
	y3.Mod(y3, sm2P)
	return sm2Point{x: x3, y: y3}
}

func sm2ScalarMult(p sm2Point, k *big.Int) sm2Point {
	res := sm2Point{inf: true}
	addend := p
	kk := new(big.Int).Set(k)
	for kk.Sign() > 0 {
		if kk.Bit(0) == 1 {
			res = sm2PointAdd(res, addend)
		}
		addend = sm2PointDouble(addend)
		kk.Rsh(kk, 1)
	}
	return res
}

func leftPad32(v *big.Int) []byte {
	b := v.Bytes()
	out := make([]byte, 32)
	if len(b) > 32 {
		copy(out, b[len(b)-32:])
		return out
	}
	copy(out[32-len(b):], b)
	return out
}

func sm3Rotl(x uint32, n int) uint32 {
	n %= 32
	if n == 0 {
		return x
	}
	return x<<n | x>>(32-n)
}

// sm3Sum implements SM3 and matches the frontend bundle's SM3 routine.
func sm3Sum(msg []byte) [32]byte {
	iv := [8]uint32{1937774191, 1226093241, 388252375, 3666478592, 2842636476, 372324522, 3817729613, 2969243214}
	var tj [64]uint32
	for i := range tj {
		if i < 16 {
			tj[i] = 2043430169
		} else {
			tj[i] = 2055708042
		}
	}
	bitLen := uint64(len(msg)) * 8
	padLen := ((len(msg) + 1 + 8 + 63) >> 6) << 6
	a := make([]byte, padLen)
	copy(a, msg)
	a[len(msg)] = 0x80
	for i := 0; i < 8; i++ {
		a[len(a)-1-i] = byte(bitLen >> (8 * uint(i)))
	}
	p0 := func(x uint32) uint32 { return x ^ sm3Rotl(x, 9) ^ sm3Rotl(x, 17) }
	p1 := func(x uint32) uint32 { return x ^ sm3Rotl(x, 15) ^ sm3Rotl(x, 23) }
	ff := func(x, y, z uint32, j int) uint32 {
		if j < 16 {
			return x ^ y ^ z
		}
		return (x & y) | (x & z) | (y & z)
	}
	gg := func(x, y, z uint32, j int) uint32 {
		if j < 16 {
			return x ^ y ^ z
		}
		return (x & y) | (^x & z)
	}
	v := iv
	var w [68]uint32
	var w1 [64]uint32
	for off := 0; off < len(a); off += 64 {
		for i := 0; i < 16; i++ {
			b := off + 4*i
			w[i] = uint32(a[b])<<24 | uint32(a[b+1])<<16 | uint32(a[b+2])<<8 | uint32(a[b+3])
		}
		for i := 16; i < 68; i++ {
			w[i] = p1(w[i-16]^w[i-9]^sm3Rotl(w[i-3], 15)) ^ sm3Rotl(w[i-13], 7) ^ w[i-6]
		}
		for i := 0; i < 64; i++ {
			w1[i] = w[i] ^ w[i+4]
		}
		A, B, C, D, E, F, G, H := v[0], v[1], v[2], v[3], v[4], v[5], v[6], v[7]
		for j := 0; j < 64; j++ {
			ss1 := sm3Rotl(sm3Rotl(A, 12)+E+sm3Rotl(tj[j], j), 7)
			ss2 := ss1 ^ sm3Rotl(A, 12)
			tt1 := ff(A, B, C, j) + D + ss2 + w1[j]
			tt2 := gg(E, F, G, j) + H + ss1 + w[j]
			D = C
			C = sm3Rotl(B, 9)
			B = A
			A = tt1
			H = G
			G = sm3Rotl(F, 19)
			F = E
			E = p0(tt2)
		}
		v[0] ^= A
		v[1] ^= B
		v[2] ^= C
		v[3] ^= D
		v[4] ^= E
		v[5] ^= F
		v[6] ^= G
		v[7] ^= H
	}
	var out [32]byte
	for i := 0; i < 8; i++ {
		out[4*i] = byte(v[i] >> 24)
		out[4*i+1] = byte(v[i] >> 16)
		out[4*i+2] = byte(v[i] >> 8)
		out[4*i+3] = byte(v[i])
	}
	return out
}

func sm3KDF(z []byte, klen int) []byte {
	out := make([]byte, 0, klen+32)
	var ctr [4]byte
	for i := uint32(1); len(out) < klen; i++ {
		binary.BigEndian.PutUint32(ctr[:], i)
		buf := make([]byte, 0, len(z)+4)
		buf = append(buf, z...)
		buf = append(buf, ctr[:]...)
		h := sm3Sum(buf)
		out = append(out, h[:]...)
	}
	return out[:klen]
}

func sm2ParsePublic(hexKey string) (sm2Point, error) {
	if len(hexKey) == 128 {
		hexKey = "04" + hexKey
	}
	if len(hexKey) != 130 || hexKey[:2] != "04" {
		return sm2Point{}, errors.New("SM2 公钥格式错误")
	}
	raw, err := hex.DecodeString(hexKey)
	if err != nil || len(raw) != 65 {
		return sm2Point{}, errors.New("SM2 公钥格式错误")
	}
	p := sm2Point{x: new(big.Int).SetBytes(raw[1:33]), y: new(big.Int).SetBytes(raw[33:65])}
	if !sm2OnCurve(p) {
		return sm2Point{}, errors.New("SM2 公钥无效")
	}
	return p, nil
}

func sm2ParsePrivate(hexKey string) (*big.Int, error) {
	raw, err := hex.DecodeString(hexKey)
	if err != nil || len(raw) == 0 || len(raw) > 32 {
		return nil, errors.New("SM2 私钥格式错误")
	}
	d := new(big.Int).SetBytes(raw)
	if d.Sign() <= 0 || d.Cmp(sm2N) >= 0 {
		return nil, errors.New("SM2 私钥超出范围")
	}
	return d, nil
}

func sm2EncryptPoint(pub sm2Point, msg []byte) (string, error) {
	if len(msg) == 0 {
		return "", errors.New("SM2 加密内容不能为空")
	}
	if !sm2OnCurve(pub) {
		return "", errors.New("SM2 公钥无效")
	}
	// k in [1, n-1]
	limit := new(big.Int).Sub(sm2N, big.NewInt(1))
	for {
		k, err := rand.Int(rand.Reader, limit)
		if err != nil {
			return "", err
		}
		k.Add(k, big.NewInt(1))
		c1 := sm2ScalarMult(sm2G, k)
		if c1.inf {
			continue
		}
		shared := sm2ScalarMult(pub, k)
		if shared.inf {
			continue
		}
		x2 := leftPad32(shared.x)
		y2 := leftPad32(shared.y)
		z := make([]byte, 0, 64)
		z = append(z, x2...)
		z = append(z, y2...)
		t := sm3KDF(z, len(msg))
		allZero := true
		for _, b := range t {
			if b != 0 {
				allZero = false
				break
			}
		}
		if allZero {
			continue
		}
		c2 := make([]byte, len(msg))
		for i := range msg {
			c2[i] = msg[i] ^ t[i]
		}
		hBuf := make([]byte, 0, 64+len(msg))
		hBuf = append(hBuf, x2...)
		hBuf = append(hBuf, msg...)
		hBuf = append(hBuf, y2...)
		c3 := sm3Sum(hBuf)
		out := make([]byte, 0, 65+32+len(c2))
		out = append(out, 0x04)
		out = append(out, leftPad32(c1.x)...)
		out = append(out, leftPad32(c1.y)...)
		out = append(out, c3[:]...)
		out = append(out, c2...)
		return hex.EncodeToString(out), nil
	}
}

func sm2Decrypt(privHex, cipherHex string) ([]byte, error) {
	d, err := sm2ParsePrivate(privHex)
	if err != nil {
		return nil, err
	}
	raw, err := hex.DecodeString(cipherHex)
	if err != nil {
		return nil, errors.New("SM2 密文格式错误")
	}
	if len(raw) < 65+32 || raw[0] != 0x04 {
		return nil, errors.New("SM2 密文长度错误")
	}
	c1 := sm2Point{x: new(big.Int).SetBytes(raw[1:33]), y: new(big.Int).SetBytes(raw[33:65])}
	if !sm2OnCurve(c1) {
		return nil, errors.New("SM2 密文点无效")
	}
	c3 := raw[65:97]
	c2 := raw[97:]
	shared := sm2ScalarMult(c1, d)
	if shared.inf {
		return nil, errors.New("SM2 共享点无效")
	}
	x2 := leftPad32(shared.x)
	y2 := leftPad32(shared.y)
	z := make([]byte, 0, 64)
	z = append(z, x2...)
	z = append(z, y2...)
	t := sm3KDF(z, len(c2))
	msg := make([]byte, len(c2))
	for i := range c2 {
		msg[i] = c2[i] ^ t[i]
	}
	hBuf := make([]byte, 0, 64+len(msg))
	hBuf = append(hBuf, x2...)
	hBuf = append(hBuf, msg...)
	hBuf = append(hBuf, y2...)
	h := sm3Sum(hBuf)
	for i := 0; i < 32; i++ {
		if h[i] != c3[i] {
			return nil, errors.New("SM2 校验失败")
		}
	}
	return msg, nil
}

var (
	sm2PubOnce   sync.Once
	sm2CachedPub sm2Point
)

func sm2PublicKey() sm2Point {
	sm2PubOnce.Do(func() {
		p, err := sm2ParsePublic(yhxtSM2PublicKey)
		if err != nil {
			panic(err)
		}
		sm2CachedPub = p
	})
	return sm2CachedPub
}

type yhxtEnvelope struct {
	T int64 `json:"_t"`
	D any   `json:"_d"`
}

// yhxtEncryptDO replicates the frontend DO(payload) helper: JSON({_t, _d})
// encrypted with SM2 and returned as lowercase hex.
func yhxtEncryptDO(payload any) (string, error) {
	body, err := json.Marshal(yhxtEnvelope{T: time.Now().UnixMilli(), D: payload})
	if err != nil {
		return "", err
	}
	return sm2EncryptPoint(sm2PublicKey(), body)
}

// directPayload builds the `_d` payload mirroring the frontend axios interceptor.
// For GET requests, the path's query string becomes the payload. For POST/DELETE,
// the body is used as the payload and the path is expected without a query.
func directPayload(method, path string, body any) (string, map[string]any, error) {
	m := method
	if m == "" {
		m = "GET"
	}
	if m == "GET" {
		u, err := url.Parse(path)
		if err != nil {
			return "", nil, fmt.Errorf("无效的请求路径: %w", err)
		}
		payload := map[string]any{}
		for k, vals := range u.Query() {
			if len(vals) == 1 {
				payload[k] = vals[0]
			} else {
				payload[k] = vals
			}
		}
		return u.Path, payload, nil
	}
	payload := map[string]any{}
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return "", nil, err
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			return "", nil, err
		}
	}
	return path, payload, nil
}
