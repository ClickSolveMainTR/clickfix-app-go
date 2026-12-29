package usecase

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/config"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/attachments/model"
)

// eicar is the harmless test string every scanner reports. It is put together
// here so that a scanner on a developer's machine leaves this file alone.
var eicar = []byte(`X5O!P%@AP[4\PZX54(P^)7CC)7}$` + `EICAR-STANDARD-ANTIVIRUS-TEST-FILE!$H+H*`)

// fakeClamd speaks INSTREAM: it reports EICAR and says OK to the rest, unless
// answer is set. An empty answer hangs up.
func fakeClamd(t *testing.T, answer *string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				command := make([]byte, len("zINSTREAM\x00"))
				if _, err := io.ReadFull(conn, command); err != nil || string(command) != "zINSTREAM\x00" {
					_, _ = io.WriteString(conn, "UNKNOWN COMMAND\x00")
					return
				}
				var data []byte
				for {
					var size uint32
					if err := binary.Read(conn, binary.BigEndian, &size); err != nil {
						return
					}
					if size == 0 {
						break
					}
					chunk := make([]byte, size)
					if _, err := io.ReadFull(conn, chunk); err != nil {
						return
					}
					data = append(data, chunk...)
				}
				reply := "stream: OK\x00"
				if bytes.Contains(data, eicar) {
					reply = "stream: Eicar-Signature FOUND\x00"
				}
				if answer != nil {
					reply = *answer
				}
				_, _ = io.WriteString(conn, reply)
			}()
		}
	}()
	return ln.Addr().String()
}

func TestClamAVScanner(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	scanner := NewClamAVScanner(fakeClamd(t, nil))
	// The signature sits across two chunks of a file with several.
	large := append(bytes.Repeat([]byte("a"), clamAVChunkSize-10), eicar...)
	large = append(large, bytes.Repeat([]byte("b"), 2*clamAVChunkSize)...)
	for name, c := range map[string]struct {
		data []byte
		want ScanResult
	}{
		"clean":          {[]byte("merhaba"), ScanResult{Status: model.ScanClean}},
		"infected":       {eicar, ScanResult{Status: model.ScanInfected, Detail: "Eicar-Signature"}},
		"infected large": {large, ScanResult{Status: model.ScanInfected, Detail: "Eicar-Signature"}},
	} {
		if got, err := scanner.Scan(ctx, ScanInput{Data: c.data}); err != nil || got != c.want {
			t.Errorf("%s = %+v, %v", name, got, err)
		}
	}
	for _, answer := range []string{"", "INSTREAM size limit exceeded. ERROR\x00", "stream: OK, almost\x00"} {
		if got, err := NewClamAVScanner(fakeClamd(t, &answer)).Scan(ctx, ScanInput{Data: []byte("x")}); err == nil {
			t.Errorf("answer %q gave %+v", answer, got)
		}
	}
}

func TestClamAVScannerGivesUp(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	silent := NewClamAVScanner(ln.Addr().String()) // connects, never answers
	silent.timeout = 50 * time.Millisecond
	start := time.Now()
	if _, err := silent.Scan(context.Background(), ScanInput{Data: []byte("x")}); err == nil {
		t.Fatal("no answer must be an error")
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("took %s", took)
	}
}

// TestClamdAddr: the address turns scanning on, and a daemon that is down
// refuses the upload.
func TestClamdAddr(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	down := ln.Addr().String()
	_ = ln.Close()
	for _, c := range []struct {
		addr   string
		status string
		err    error
	}{
		{"", model.ScanSkipped, nil},
		{fakeClamd(t, nil), model.ScanClean, nil},
		{down, "", ErrScanUnavailable},
	} {
		f := newFixture(t, config.AttachmentConfig{MaxFileBytes: 1 << 20, ClamdAddr: c.addr})
		att, err := f.upload(t, "a.txt", "text/plain", []byte("merhaba"))
		if !errors.Is(err, c.err) || att.ScanStatus != c.status {
			t.Errorf("%q = %q, %v", c.addr, att.ScanStatus, err)
		}
	}
}
