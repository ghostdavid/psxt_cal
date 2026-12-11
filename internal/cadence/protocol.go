package cadence

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

const maxRequest = 16 << 20

type wire struct {
	net.Conn
	key, nonce []byte
}
type event struct {
	ID   uint64 `json:"id"`
	Kind string `json:"kind"`
	Text string `json:"text"`
	Step uint64 `json:"step"`
}

func mac(key []byte, parts ...[]byte) []byte {
	h := hmac.New(sha256.New, key)
	for _, p := range parts {
		h.Write(p)
	}
	return h.Sum(nil)
}
func readN(r io.Reader, n int) ([]byte, error) {
	p := make([]byte, n)
	_, e := io.ReadFull(r, p)
	return p, e
}
func writeAll(w io.Writer, p []byte) error {
	for len(p) > 0 {
		n, e := w.Write(p)
		if e != nil {
			return e
		}
		if n <= 0 {
			return io.ErrShortWrite
		}
		p = p[n:]
	}
	return nil
}

func (w *wire) send(data []byte) error {
	if len(data) > maxRequest {
		return errors.New("任务超过单次会话限制 16 MiB")
	}
	head := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
	tag := mac(w.key, []byte("job"), w.nonce, head, data)
	w.SetWriteDeadline(time.Now().Add(15 * time.Second))
	defer w.SetWriteDeadline(time.Time{})
	for _, p := range [][]byte{head, data, tag} {
		if err := writeAll(w, p); err != nil {
			return err
		}
	}
	return nil
}
func (w *wire) acknowledge(id, step uint64) error {
	data, err := json.Marshal(struct {
		ID   uint64 `json:"id"`
		Kind string `json:"kind"`
		Step uint64 `json:"step"`
	}{ID: id, Kind: "ack", Step: step})
	if err != nil {
		return err
	}
	return w.send(data)
}

func (w *wire) next() (event, error) {
	var e event
	head, err := readN(w, 4)
	if err != nil {
		return e, err
	}
	n := binary.BigEndian.Uint32(head)
	if n == 0 || n > 64<<10 {
		return e, errors.New("Cadence 回报长度无效")
	}
	p, err := readN(w, int(n))
	if err != nil {
		return e, err
	}
	tag, err := readN(w, 32)
	if err != nil {
		return e, err
	}
	if !hmac.Equal(tag, mac(w.key, []byte("event"), w.nonce, head, p)) {
		return e, errors.New("Cadence 回报认证失败")
	}
	if err = json.Unmarshal(p, &e); err != nil {
		return e, fmt.Errorf("无效的 Cadence 回报：%w", err)
	}
	return e, nil
}
