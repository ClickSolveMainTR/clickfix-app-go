package usecase

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"net"
	"strings"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/attachments/model"
)

const (
	clamAVTimeout   = 20 * time.Second // below the write timeout of the API
	clamAVChunkSize = 64 << 10
	clamAVMaxReply  = 4 << 10
)

// ClamAVScanner asks a clamd daemon over TCP with the INSTREAM command
// (TMS-25). Every answer that is not a verdict is an error, so the upload is
// refused; that covers a file above clamd's StreamMaxLength.
type ClamAVScanner struct {
	addr    string
	timeout time.Duration
}

// NewClamAVScanner builds a scanner for the clamd at addr (host:port).
func NewClamAVScanner(addr string) *ClamAVScanner {
	return &ClamAVScanner{addr: addr, timeout: clamAVTimeout}
}

// Scan implements Scanner.
func (c *ClamAVScanner) Scan(ctx context.Context, in ScanInput) (ScanResult, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", c.addr)
	if err != nil {
		return ScanResult{}, fmt.Errorf("clamd: %w", err)
	}
	defer func() { _ = conn.Close() }()
	// Closing the connection ends a read or write that is under way.
	defer context.AfterFunc(ctx, func() { _ = conn.Close() })()

	sendErr := sendInstream(conn, in.Data)
	// clamd answers and hangs up in the middle of a file that is too large, so
	// its answer says more than the failed write.
	raw, readErr := io.ReadAll(io.LimitReader(conn, clamAVMaxReply))
	reply := strings.TrimSpace(strings.TrimRight(string(raw), "\x00"))
	verdict := strings.TrimPrefix(reply, "stream: ")
	if signature, found := strings.CutSuffix(verdict, " FOUND"); found {
		return ScanResult{Status: model.ScanInfected, Detail: signature}, nil
	}
	switch {
	case sendErr != nil && reply == "":
		return ScanResult{}, fmt.Errorf("clamd: send: %w", sendErr)
	case readErr != nil && reply == "":
		return ScanResult{}, fmt.Errorf("clamd: read: %w", readErr)
	case sendErr != nil || verdict != "OK":
		return ScanResult{}, fmt.Errorf("clamd: unexpected answer %q", reply)
	}
	return ScanResult{Status: model.ScanClean}, nil
}

// sendInstream writes the command, the data in chunks that carry their length,
// and the empty chunk that ends it.
func sendInstream(w io.Writer, data []byte) error {
	if _, err := io.WriteString(w, "zINSTREAM\x00"); err != nil {
		return err
	}
	var size [4]byte
	for r := bytes.NewReader(data); r.Len() > 0; {
		n := min(r.Len(), clamAVChunkSize)
		if n < 0 || n > math.MaxUint32 {
			return fmt.Errorf("clamav: chunk of %d bytes", n)
		}
		binary.BigEndian.PutUint32(size[:], uint32(n))
		if _, err := w.Write(size[:]); err != nil {
			return err
		}
		if _, err := io.CopyN(w, r, int64(n)); err != nil {
			return err
		}
	}
	binary.BigEndian.PutUint32(size[:], 0)
	_, err := w.Write(size[:])
	return err
}
