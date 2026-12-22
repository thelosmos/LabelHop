// Package tunnel moves bytes between network connections and multiplexed streams.
package tunnel

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"github.com/libp2p/go-yamux/v5"
)

const maxDatagram = 65535

// Config returns the multiplexer settings for a side that accepts up to
// maxIncoming streams at once.
func Config(maxIncoming uint32) *yamux.Config {
	cfg := yamux.DefaultConfig()
	cfg.EnableKeepAlive = true
	cfg.KeepAliveInterval = 10 * time.Second
	cfg.ConnectionWriteTimeout = 10 * time.Second
	cfg.MaxIncomingStreams = maxIncoming
	cfg.AcceptBacklog = 1024
	cfg.LogOutput = io.Discard
	return cfg
}

// Abort closes a TCP connection with a reset, so that the peer sees a failure
// rather than a clean end.
func Abort(conn net.Conn) {
	if tcp, ok := conn.(*net.TCPConn); ok {
		_ = tcp.SetLinger(0)
	}
	_ = conn.Close()
}

// Splice copies both ways until both directions end. A clean end in one
// direction is passed on as a half-close; a failure resets both sides.
func Splice(conn *net.TCPConn, stream *yamux.Stream) {
	var wg sync.WaitGroup
	pipe := func(dst io.Writer, src io.Reader, closeWrite func() error) {
		defer wg.Done()
		if _, err := io.Copy(dst, src); err != nil {
			Abort(conn)
			_ = stream.Reset()
			return
		}
		_ = closeWrite()
	}
	wg.Add(2)
	go pipe(struct{ io.Writer }{stream}, struct{ io.Reader }{conn}, stream.CloseWrite)
	go pipe(struct{ io.Writer }{conn}, struct{ io.Reader }{stream}, conn.CloseWrite)
	wg.Wait()
	_ = conn.Close()
	_ = stream.Close()
}

// WriteDatagram frames one UDP payload onto a stream.
func WriteDatagram(w io.Writer, payload []byte) error {
	if len(payload) > maxDatagram {
		return errors.New("datagram too large")
	}
	buf := binary.BigEndian.AppendUint16(make([]byte, 0, len(payload)+2), uint16(len(payload)))
	_, err := w.Write(append(buf, payload...))
	return err
}

// ReadDatagram reads one framed payload into buf, which must hold 65535 bytes.
func ReadDatagram(r io.Reader, buf []byte) (int, error) {
	var head [2]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, err
	}
	return io.ReadFull(r, buf[:binary.BigEndian.Uint16(head[:])])
}
