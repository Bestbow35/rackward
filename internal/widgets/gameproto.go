package widgets

// Game server queries (M35: gamedig and minecraft). Homepage uses the gamedig
// and minecraftping-js libraries; Rackward speaks the two protocols most home
// servers answer, read only and with a deadline:
//
//   - Minecraft's Server List Ping (TCP): a handshake that asks for the
//     status, then one status request. It is what the game's server list
//     sends, and it can't change anything.
//   - Valve's A2S_INFO (UDP), which Source, GoldSrc and most dedicated game
//     servers answer: one info request, repeated once with the server's
//     challenge when it asks for one.

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"time"
)

// gameQuery asks a game server for its status with protocol proto
// ("minecraft" or "valve") at addr (host:port). A var so tests answer it.
var gameQuery = func(ctx context.Context, proto, addr string) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, ReadTimeout)
	defer cancel()
	switch proto {
	case "minecraft":
		return minecraftPing(ctx, addr)
	case "valve":
		return a2sInfo(ctx, addr)
	}
	return nil, fmt.Errorf("protocol %q isn't supported", proto)
}

// maxMCStatus caps a Minecraft status answer (a modded server lists its mods).
const maxMCStatus = 256 << 10

func minecraftPing(ctx context.Context, addr string) (map[string]any, error) {
	host, portS, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	port, err := strconv.ParseUint(portS, 10, 16)
	if err != nil {
		return nil, err
	}
	if len(host) > 255 {
		return nil, errors.New("minecraft: a host name that long can't be sent")
	}
	var dl net.Dialer
	start := time.Now()
	conn, err := dl.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	if d, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(d)
	}
	// Handshake: id 0, protocol version (-1: any), address, port, next state 1 (status).
	var hs bytes.Buffer
	hs.WriteByte(0x00)
	putVarint(&hs, -1)
	putVarint(&hs, int32(len(host))) //nolint:gosec // at most 255, checked above
	hs.WriteString(host)
	_ = binary.Write(&hs, binary.BigEndian, uint16(port))
	putVarint(&hs, 1)
	var out bytes.Buffer
	putVarint(&out, int32(hs.Len())) //nolint:gosec // a handshake of under 300 bytes
	out.Write(hs.Bytes())
	out.Write([]byte{0x01, 0x00}) // status request: length 1, id 0
	if _, err := conn.Write(out.Bytes()); err != nil {
		return nil, err
	}
	r := &byteReader{r: conn}
	n, err := readVarint(r)
	if err != nil {
		return nil, fmt.Errorf("minecraft: %w", err)
	}
	if n <= 0 || n > maxMCStatus {
		return nil, errors.New("minecraft: an answer of a size no server sends")
	}
	pkt := make([]byte, n)
	if _, err := io.ReadFull(conn, pkt); err != nil {
		return nil, fmt.Errorf("minecraft: %w", err)
	}
	ping := time.Since(start)
	pr := &byteReader{r: bytes.NewReader(pkt)}
	if id, err := readVarint(pr); err != nil || id != 0 {
		return nil, errors.New("minecraft: not a status answer")
	}
	l, err := readVarint(pr)
	if err != nil || l < 0 || int(l) > len(pkt) {
		return nil, errors.New("minecraft: not a status answer")
	}
	js := make([]byte, l)
	if _, err := io.ReadFull(pr.r, js); err != nil {
		return nil, errors.New("minecraft: a short status answer")
	}
	var st map[string]any
	if err := json.Unmarshal(js, &st); err != nil {
		return nil, errors.New("minecraft: the status isn't JSON")
	}
	d := Docs{"s": st}
	out2 := map[string]any{"online": true, "version": get(d, "s", "version.name"),
		"players": get(d, "s", "players.online"), "maxplayers": get(d, "s", "players.max"),
		"ping": float64(ping.Milliseconds())}
	if desc, ok := get(d, "s", "description").(string); ok {
		out2["name"] = desc
	} else if t, ok := get(d, "s", "description.text").(string); ok {
		out2["name"] = t
	}
	return out2, nil
}

type byteReader struct{ r io.Reader }

func (b *byteReader) ReadByte() (byte, error) {
	var p [1]byte
	_, err := io.ReadFull(b.r, p[:])
	return p[0], err
}

// putVarint writes Minecraft's VarInt: the two's-complement bits, 7 at a time
// (the conversions below reinterpret bits on purpose).
func putVarint(b *bytes.Buffer, v int32) {
	u := uint32(v) //nolint:gosec // -1 is sent as its 32 bits
	for {
		if u&^0x7f == 0 {
			b.WriteByte(byte(u))
			return
		}
		b.WriteByte(byte(u&0x7f | 0x80)) //nolint:gosec // 7 bits and the flag
		u >>= 7
	}
}

func readVarint(r io.ByteReader) (int32, error) {
	var v uint32
	for i := 0; i < 5; i++ {
		b, err := r.ReadByte()
		if err != nil {
			return 0, err
		}
		v |= uint32(b&0x7f) << (7 * i)
		if b&0x80 == 0 {
			return int32(v), nil //nolint:gosec // the VarInt's 32 bits, as Minecraft means them
		}
	}
	return 0, errors.New("a varint too long")
}

// a2sRequest is A2S_INFO: 0xFFFFFFFF 'T' "Source Engine Query\0".
var a2sRequest = append([]byte{0xFF, 0xFF, 0xFF, 0xFF, 'T'}, []byte("Source Engine Query\x00")...)

func a2sInfo(ctx context.Context, addr string) (map[string]any, error) {
	var dl net.Dialer
	conn, err := dl.DialContext(ctx, "udp", addr)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	if d, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(d)
	}
	req := a2sRequest
	buf := make([]byte, 1400)
	for try := 0; try < 2; try++ {
		start := time.Now()
		if _, err := conn.Write(req); err != nil {
			return nil, err
		}
		n, err := conn.Read(buf)
		if err != nil {
			return nil, fmt.Errorf("no answer from the game server: %w", err)
		}
		ping := time.Since(start)
		p := buf[:n]
		if len(p) < 5 || !bytes.Equal(p[:4], []byte{0xFF, 0xFF, 0xFF, 0xFF}) {
			return nil, errors.New("not an A2S answer (split answers aren't read)")
		}
		switch p[4] {
		case 0x41: // S2C_CHALLENGE: ask again with the challenge
			if len(p) < 9 {
				return nil, errors.New("a short challenge")
			}
			req = append(append([]byte{}, a2sRequest...), p[5:9]...)
			continue
		case 0x49:
			info, err := parseA2SInfo(p[5:])
			if err != nil {
				return nil, err
			}
			info["ping"] = float64(ping.Milliseconds())
			return info, nil
		}
		return nil, fmt.Errorf("an A2S answer of type 0x%02x, not info", p[4])
	}
	return nil, errors.New("the server kept asking for a challenge")
}

// parseA2SInfo reads A2S_INFO's answer after its header byte.
func parseA2SInfo(p []byte) (map[string]any, error) {
	r := bytes.NewReader(p)
	if _, err := r.ReadByte(); err != nil { // protocol
		return nil, errors.New("a short info answer")
	}
	cstr := func() (string, error) {
		var b []byte
		for {
			c, err := r.ReadByte()
			if err != nil {
				return "", errors.New("a short info answer")
			}
			if c == 0 {
				return string(b), nil
			}
			if len(b) < 256 {
				b = append(b, c)
			}
		}
	}
	var s [4]string
	for i := range s {
		v, err := cstr()
		if err != nil {
			return nil, err
		}
		s[i] = v
	}
	var rest struct {
		ID                     uint16
		Players, Max, Bots     uint8
		ServerType, OS, Hidden uint8
	}
	if err := binary.Read(r, binary.LittleEndian, &rest); err != nil {
		return nil, errors.New("a short info answer")
	}
	return map[string]any{"online": true, "name": s[0], "map": s[1], "game": s[3],
		"players": float64(rest.Players), "maxplayers": float64(rest.Max), "bots": float64(rest.Bots)}, nil
}
